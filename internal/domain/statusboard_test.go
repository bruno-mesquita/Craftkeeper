package domain

import "testing"

func TestConnectionAddress(t *testing.T) {
	for _, c := range []struct {
		host string
		port int
		want string
	}{
		{"", 25601, ""},
		{"minecraft.example.com", 25601, "minecraft.example.com:25601"},
		{"minecraft.example.com", 25565, "minecraft.example.com"},
		{"192.0.2.1", 25601, "192.0.2.1:25601"},
		{"2001:db8::1", 25601, "[2001:db8::1]:25601"},
		{"2001:db8::1", 25565, "[2001:db8::1]"},
	} {
		if got := ConnectionAddress(c.host, c.port); got != c.want {
			t.Errorf("ConnectionAddress(%q, %d) = %q, want %q", c.host, c.port, got, c.want)
		}
	}
}
