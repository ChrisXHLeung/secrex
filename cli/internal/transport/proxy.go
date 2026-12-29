package transport

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// proxyFor returns the proxy for host from the environment, or nil for a direct connection. HTTPS_PROXY comes before
// ALL_PROXY. A proxy that cannot be used is an error and never becomes a direct connection. The standard library ignores
// ALL_PROXY, and also an address that it cannot parse.
func proxyFor(host string) (*url.URL, error) {
	name, value := firstEnv("HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy")
	if value == "" {
		return nil, nil
	}
	if _, exceptions := firstEnv("NO_PROXY", "no_proxy"); bypassesProxy(host, exceptions) {
		return nil, nil
	}
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	proxy, err := url.Parse(value)
	if err != nil || proxy.Hostname() == "" {
		return nil, fmt.Errorf("the proxy address in %s is not valid", name)
	}
	switch proxy.Scheme {
	case "http", "https", "socks5", "socks5h":
		return proxy, nil
	}
	return nil, fmt.Errorf("the type of the proxy in %s is not supported; use http://, https://, socks5://, or socks5h://", name)
}

// firstEnv returns the first of the variables that is not empty.
func firstEnv(names ...string) (name, value string) {
	for _, name := range names {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return name, value
		}
	}
	return "", ""
}

// bypassesProxy reports whether host, a domain name, is in the list of NO_PROXY. An entry also stands for all names
// below it, with or without a dot or "*." at the start. "*" stands for every host. All requests go to port 443.
func bypassesProxy(host, exceptions string) bool {
	for _, entry := range strings.FieldsFunc(strings.ToLower(exceptions), func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if entry == "*" {
			return true
		}
		entry = strings.TrimSuffix(entry, ":443")
		entry = strings.TrimPrefix(strings.TrimPrefix(entry, "*"), ".")
		if entry != "" && (host == entry || strings.HasSuffix(host, "."+entry)) {
			return true
		}
	}
	return false
}
