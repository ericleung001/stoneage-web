package main

import "testing"

func TestStaticIconHeaders(t *testing.T) {
	cases := []struct {
		path, ct, cc string
		ok           bool
	}{
		{"/favicon.ico", "image/x-icon", "public, max-age=86400", true},
		{"/favicon-16x16.png", "image/png", "public, max-age=604800, immutable", true},
		{"/favicon-32x32.png", "image/png", "public, max-age=604800, immutable", true},
		{"/favicon-48x48.png", "image/png", "public, max-age=604800, immutable", true},
		{"/apple-touch-icon.png", "image/png", "public, max-age=604800, immutable", true},
		{"/icon-192.png", "image/png", "public, max-age=604800, immutable", true},
		{"/icon-512.png", "image/png", "public, max-age=604800, immutable", true},
		{"/manifest.webmanifest", "application/manifest+json", "public, max-age=86400", true},
		{"/index.html", "", "", false},
		{"/dist/main.js", "", "", false},
	}
	for _, c := range cases {
		ct, cc, ok := staticIconHeaders(c.path)
		if ct != c.ct || cc != c.cc || ok != c.ok {
			t.Errorf("%s: got (%q,%q,%v) want (%q,%q,%v)", c.path, ct, cc, ok, c.ct, c.cc, c.ok)
		}
	}
}
