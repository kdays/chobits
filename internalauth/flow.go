package internalauth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/kdays/chobits/kdaysuc"
)

// CodeExchanger is implemented by kdaysuc.Client. ExchangeCode must bind the
// token exchange to the exact redirect URI used to issue the authorization code.
type CodeExchanger interface {
	ExchangeCode(ctx context.Context, accessCode, redirectURI string, expireIn int) (string, error)
	UserInfo(ctx context.Context, accessToken string) (kdaysuc.UserInfo, error)
}

type FlowConfig struct {
	PublicHost     string
	ClientID       string
	RedirectURI    string
	StateSecret    []byte
	StateTTL       time.Duration
	AccessTokenTTL time.Duration
}

// Flow implements the browser-facing portion of internal UC login without
// binding itself to Gin or net/http. Start returns a random nonce; the caller
// must persist it in a short-lived HttpOnly cookie and pass it back as
// expectedNonce in Finish. That nonce is what binds the signed state to this
// browser and prevents login CSRF.
type Flow struct {
	publicHost     string
	clientID       string
	redirectURI    string
	stateSecret    []byte
	stateTTL       time.Duration
	accessTokenTTL time.Duration
	now            func() time.Time
}

type FlowStart struct {
	URL       string
	State     string
	Nonce     string
	ExpiresAt int64
}

func NewFlow(config FlowConfig) (*Flow, error) {
	flow := &Flow{
		publicHost:     strings.TrimSpace(config.PublicHost),
		clientID:       strings.TrimSpace(config.ClientID),
		redirectURI:    strings.TrimSpace(config.RedirectURI),
		stateSecret:    append([]byte(nil), config.StateSecret...),
		stateTTL:       config.StateTTL,
		accessTokenTTL: config.AccessTokenTTL,
		now:            time.Now,
	}
	if flow.publicHost == "" || flow.clientID == "" || flow.redirectURI == "" {
		return nil, fmt.Errorf("%w: public host, client id and redirect uri required", ErrFlowConfigInvalid)
	}
	if !validAbsoluteHTTPURL(flow.publicHost) || !validAbsoluteHTTPURL(flow.redirectURI) {
		return nil, fmt.Errorf("%w: public host and redirect uri must be absolute http(s) URLs", ErrFlowConfigInvalid)
	}
	if len(flow.stateSecret) < 32 {
		return nil, fmt.Errorf("%w: state secret must be at least 32 bytes", ErrFlowConfigInvalid)
	}
	if flow.stateTTL <= 0 {
		flow.stateTTL = defaultFlowStateTTL
	}
	if flow.stateTTL > time.Hour {
		return nil, fmt.Errorf("%w: state ttl too long", ErrFlowConfigInvalid)
	}
	if flow.accessTokenTTL <= 0 {
		flow.accessTokenTTL = defaultFlowAccessTokenTTL
	}
	if flow.accessTokenTTL > time.Hour {
		return nil, fmt.Errorf("%w: access token ttl too long", ErrFlowConfigInvalid)
	}
	return flow, nil
}

func (flow *Flow) Start(returnTo string) (*FlowStart, error) {
	if flow == nil {
		return nil, fmt.Errorf("%w: nil flow", ErrFlowConfigInvalid)
	}
	returnTo = strings.TrimSpace(returnTo)
	if returnTo != "" {
		if err := ValidateReturnTo(returnTo); err != nil {
			return nil, err
		}
	}
	nonce, err := randomFlowNonce()
	if err != nil {
		return nil, err
	}
	now := flow.now().Unix()
	state := FlowState{
		Nonce:       nonce,
		ClientID:    flow.clientID,
		RedirectURI: flow.redirectURI,
		ReturnTo:    returnTo,
		IssuedAt:    now,
		ExpiresAt:   now + int64(durationSecondsCeil(flow.stateTTL)),
	}
	stateToken, err := flow.encodeState(state)
	if err != nil {
		return nil, err
	}

	loginURL, err := url.Parse(flow.publicHost)
	if err != nil {
		return nil, fmt.Errorf("%w: public host parse: %v", ErrFlowConfigInvalid, err)
	}
	loginURL.Path = strings.TrimRight(loginURL.Path, "/") + "/sso/login/"
	query := loginURL.Query()
	query.Set("client_id", flow.clientID)
	query.Set("redirect_uri", flow.redirectURI)
	query.Set("state", stateToken)
	loginURL.RawQuery = query.Encode()

	return &FlowStart{
		URL:       loginURL.String(),
		State:     stateToken,
		Nonce:     nonce,
		ExpiresAt: state.ExpiresAt,
	}, nil
}

// Finish verifies state and the browser cookie nonce, exchanges the code with
// the exact redirect URI, and converts the UC profile into an identity. It does
// not authorize the user; applications must still apply their local ACLs.
func (flow *Flow) Finish(ctx context.Context, exchanger CodeExchanger, code, stateToken, expectedNonce string) (*FlowResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if exchanger == nil {
		return nil, fmt.Errorf("%w: nil code exchanger", ErrFlowConfigInvalid)
	}
	state, err := flow.VerifyState(stateToken)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(state.Nonce), []byte(strings.TrimSpace(expectedNonce))) != 1 {
		return nil, ErrFlowStateNonceMismatch
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("%w: empty authorization code", ErrFlowConfigInvalid)
	}

	accessToken, err := exchanger.ExchangeCode(ctx, code, flow.redirectURI, durationSecondsCeil(flow.accessTokenTTL))
	if err != nil {
		return nil, err
	}
	userInfo, err := exchanger.UserInfo(ctx, accessToken)
	if err != nil {
		return nil, err
	}
	identity := IdentityFromUserInfo(userInfo)
	if identity.Subject == "" {
		return nil, ErrFlowIdentityMissing
	}
	return &FlowResult{State: *state, Identity: identity}, nil
}

func validAbsoluteHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	if err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return false
	}
	return parsed.Scheme == "https" || parsed.Scheme == "http"
}

func randomFlowNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func durationSecondsCeil(value time.Duration) int {
	if value <= 0 {
		return 0
	}
	return int((value-1)/time.Second) + 1
}
