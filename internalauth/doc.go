// Package internalauth implements the shared transport-independent pieces of
// KDays internal admin authentication: browser login state and UC code
// exchange, plus signed breakglass credentials. It deliberately does not make
// authorization decisions; each application must still resolve the returned or
// asserted identity against its own permissions.
package internalauth
