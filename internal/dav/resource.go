package dav

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrResourcePathOutsideCollection reports that a resource path the caller
// supplied does not live inside one of the user's own collections.
var ErrResourcePathOutsideCollection = errors.New("dav: resource path is outside the user's collection")

// maxPathDecodePasses bounds how many times ValidateResourcePath undoes
// percent-encoding, so a double-encoded traversal is still seen.
const maxPathDecodePasses = 3

// ValidateResourcePath checks that path names a resource inside one of
// collections before it reaches the go-webdav client. go-webdav resolves a
// leading-slash path as-is against the *configured* DAV host
// (go-webdav v0.8 internal/client.go, ResolveHref), so a path taken from a
// request would otherwise address any resource on the shared DAV server with
// the user's own credentials. The check belongs here rather than in a handler
// so every caller inherits it.
//
// collections are the paths discovery returned for the user; a path is accepted
// when it is one of them plus at least one segment. Relative paths are rejected
// because they resolve against the endpoint, which is not a collection.
func ValidateResourcePath(collections []string, path string) error {
	if path == "" {
		return errors.New("dav: resource path must not be empty")
	}
	decoded := path
	for range maxPathDecodePasses {
		next, err := url.PathUnescape(decoded)
		if err != nil || next == decoded {
			break
		}
		decoded = next
	}
	if !strings.HasPrefix(decoded, "/") {
		return fmt.Errorf("%w: %q is not an absolute collection path", ErrResourcePathOutsideCollection, path)
	}
	for segment := range strings.SplitSeq(decoded, "/") {
		if segment == ".." {
			return fmt.Errorf("%w: %q traverses upwards", ErrResourcePathOutsideCollection, path)
		}
	}
	for _, collection := range collections {
		prefix := strings.TrimSuffix(collection, "/")
		if prefix == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(decoded, prefix+"/"); ok && rest != "" {
			return nil
		}
	}
	return fmt.Errorf("%w: %q is not inside %s", ErrResourcePathOutsideCollection, path, strings.Join(collections, ", "))
}
