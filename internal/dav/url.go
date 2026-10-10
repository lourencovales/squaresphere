package dav

import "net/url"

// RedactedURL returns a URL string safe to log: any userinfo password is
// replaced. An unparseable endpoint yields an empty string. The CardDAV and
// CalDAV clients share this so the two discovery-fallback log sites cannot
// drift.
func RedactedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Redacted()
}

// EndpointPath returns the path component of a DAV endpoint URL, or "/" when it
// is empty or unparseable. It is used as the observable fallback path when
// discovery reaches no collection.
func EndpointPath(endpoint string) string {
	u, err := url.Parse(endpoint)
	if err != nil || u.Path == "" {
		return "/"
	}
	return u.Path
}
