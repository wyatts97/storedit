package server

import (
	"fmt"
	"net/url"
	"strings"
)

// ParseURLs reads the public addresses people open Storedit at, separated by
// commas, and returns each as a plain origin such as https://media.example.com.
func ParseURLs(list string) ([]string, error) {
	var out []string
	for part := range strings.SplitSeq(list, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		u, err := url.Parse(part)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return nil, fmt.Errorf("the public address %q must look like https://media.example.com", part)
		}
		if strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return nil, fmt.Errorf("the public address %q must be only the site, with nothing after it; Storedit needs its own (sub)domain", part)
		}
		// Browsers leave the usual port out of the origin they send.
		host := strings.ToLower(u.Host)
		host = strings.TrimSuffix(host, map[string]string{"http": ":80", "https": ":443"}[u.Scheme])
		out = append(out, u.Scheme+"://"+strings.TrimSuffix(host, ":"))
	}
	return out, nil
}

// secureURL is the first public address with https, if there is one.
func (s *Server) secureURL() string {
	for _, u := range s.URLs {
		if strings.HasPrefix(u, "https://") {
			return u
		}
	}
	return ""
}
