package auth

// ACL maps a fully-qualified gRPC method name to the set of caller
// service identities allowed to invoke it. A nil ACL means "no
// authorization" — every authenticated caller is allowed. An empty
// (non-nil) ACL means "deny all" — every method requires an explicit
// allow-list entry.
//
// Caller identity comes from the JWT `service` claim, set by the live
// interceptor at request time; it is the *logical* peer name and is
// independent of transport credentials. Pair this with mTLS for
// defense-in-depth.
type ACL map[string]map[string]bool

// Allow reports whether `caller` may invoke `method`. Methods absent
// from the map are denied.
func (a ACL) Allow(method, caller string) bool {
	if a == nil {
		return true
	}
	allowed, ok := a[method]
	if !ok {
		return false
	}
	return allowed[caller]
}
