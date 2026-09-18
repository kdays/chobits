package apppolicy

import "strings"

type Entry struct {
	GrantID             uint64     `json:"grant_id,omitempty"`
	ClientID            string     `json:"client_id"`
	UCAPIKey            string     `json:"uc_api_key"`
	Secret              string     `json:"secret"`
	SkipSign            bool       `json:"skip_sign"`
	UnboundToken        bool       `json:"unbound_token"`
	Mode                string     `json:"mode"`
	AllowCrossAuthorize bool       `json:"allow_cross_authorize"`
	Rules               []PathRule `json:"rules"`
	Keys                []string   `json:"keys"`
}

type Snapshot struct {
	Version    int64             `json:"version"`
	Service    string            `json:"service"`
	Entries    []Entry           `json:"entries"`
	byKey      map[string]*Entry `json:"-"`
	byUCAPIKey map[string]*Entry `json:"-"`
}

func (s *Snapshot) Index() {
	if s == nil {
		return
	}
	s.byKey = make(map[string]*Entry, len(s.Entries)*2)
	s.byUCAPIKey = make(map[string]*Entry, len(s.Entries))
	for i := range s.Entries {
		entry := &s.Entries[i]
		for _, key := range entry.Keys {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			s.byKey[key] = entry
		}
		if uc := strings.TrimSpace(entry.UCAPIKey); uc != "" {
			s.byUCAPIKey[uc] = entry
		}
	}
}

func (s *Snapshot) Lookup(key string) *Entry {
	if s == nil {
		return nil
	}
	if s.byKey == nil {
		s.Index()
	}
	return s.byKey[strings.TrimSpace(key)]
}

type AdminItem struct {
	GrantID      uint64 `json:"grant_id"`
	ClientID     string `json:"client_id"`
	Key          string `json:"key"`
	Secret       string `json:"secret"`
	SkipSign     bool   `json:"skip_sign"`
	Mode         string `json:"mode"`
	UnboundToken bool   `json:"unbound_token"`
}

func AdminItems(snap *Snapshot) []AdminItem {
	if snap == nil {
		return []AdminItem{}
	}
	out := make([]AdminItem, 0, len(snap.Entries))
	for _, entry := range snap.Entries {
		keys := entry.Keys
		if len(keys) == 0 {
			keys = []string{""}
		}
		for _, key := range keys {
			out = append(out, AdminItem{
				GrantID:      entry.GrantID,
				ClientID:     entry.ClientID,
				Key:          key,
				Secret:       entry.Secret,
				SkipSign:     entry.SkipSign,
				Mode:         entry.Mode,
				UnboundToken: entry.UnboundToken,
			})
		}
	}
	return out
}

func (s *Snapshot) LookupByUCAPIKey(key string) *Entry {
	if s == nil {
		return nil
	}
	if s.byUCAPIKey == nil {
		s.Index()
	}
	return s.byUCAPIKey[strings.TrimSpace(key)]
}
