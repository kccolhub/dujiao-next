// Package visitorgeo reads approximate, non-authoritative Cloudflare location hints.
package visitorgeo

import (
	"net/url"
	"regexp"
	"strings"
)

type Location struct {
	Country    string `json:"country,omitempty"`
	Region     string `json:"region,omitempty"`
	RegionCode string `json:"region_code,omitempty"`
	City       string `json:"city,omitempty"`
}

type Request interface {
	ClientIP() string
	RemoteIP() string
	GetHeader(string) string
}

var country = regexp.MustCompile("^[A-Z]{2}$")
var code = regexp.MustCompile("^[A-Z0-9]{1,3}$")
var name = regexp.MustCompile(`^[\p{L}\p{M}\p{N} .,'’()\-]{1,80}$`)

func place(s string) string {
	if len(s) > 720 {
		return ""
	}
	v, err := url.PathUnescape(s)
	if err != nil || !name.MatchString(v) {
		return ""
	}
	return strings.Join(strings.Fields(v), " ")
}

// Read follows Gin's proxy policy. Never use these hints for authorization.
func Read(r Request) Location {
	if r.ClientIP() == r.RemoteIP() {
		return Location{}
	}
	c := r.GetHeader("CF-IPCountry")
	if !country.MatchString(c) || c == "XX" {
		return Location{}
	}
	loc := Location{Country: c, Region: place(r.GetHeader("CF-Region")), City: place(r.GetHeader("CF-IPCity"))}
	if v := r.GetHeader("CF-Region-Code"); code.MatchString(v) {
		loc.RegionCode = v
	}
	return loc
}
