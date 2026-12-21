// Package oauthhttp adds root protected-resource discovery for OAuth clients.
package oauthhttp

import (
	"net/http"
	"strings"
	"time"
)

const (
	protectedResourcePath   = "/.well-known/oauth-protected-resource"
	authServerPath          = "/.well-known/oauth-authorization-server"
	openIDConfigurationPath = "/.well-known/openid-configuration"
)

// NewClient tries root metadata when path-specific metadata is absent.
func NewClient() *http.Client {
	return &http.Client{
		Timeout:   30 * time.Second,
		Transport: &rootMetadataTransport{base: http.DefaultTransport},
	}
}

type rootMetadataTransport struct {
	base http.RoundTripper
}

func (t *rootMetadataTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || req.Method != http.MethodGet || resp.StatusCode != http.StatusNotFound {
		return resp, err
	}
	rootPath := rootWellKnownPath(req.URL.EscapedPath())
	if rootPath == "" {
		return resp, nil
	}

	// mcp-go v1.10.0 gives up after a path-specific well-known 404:
	//   - PRM: skips the root metadata before authorization-server discovery.
	//   - AS metadata: jumps to guessed default endpoints (/register, ...).
	// Servers such as Atlassian publish it only at the root, so retry there
	// once and let the SDK continue with what it finds.
	resp.Body.Close()
	root := req.Clone(req.Context())
	root.URL.Path = rootPath
	root.URL.RawPath = ""
	root.URL.RawQuery = ""
	root.URL.ForceQuery = false
	root.URL.Fragment = ""
	root.URL.RawFragment = ""
	return t.base.RoundTrip(root)
}

// rootWellKnownPath maps a path-scoped well-known URL ("<prefix>/<issuer path>")
// to its root form. It returns "" for anything else, including an empty suffix.
func rootWellKnownPath(path string) string {
	for _, prefix := range []string{protectedResourcePath, authServerPath, openIDConfigurationPath} {
		if len(path) > len(prefix)+1 && strings.HasPrefix(path, prefix+"/") {
			return prefix
		}
	}
	return ""
}
