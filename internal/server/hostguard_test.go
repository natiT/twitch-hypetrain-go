package server

import "testing"

func TestIsLocalHost(t *testing.T) {
	tests := []struct {
		name string
		host string
		want bool
	}{
		{name: "localhost with port", host: "localhost:7171", want: true},
		{name: "localhost without port", host: "localhost", want: true},
		{name: "localhost in capitals", host: "LOCALHOST:7171", want: true},
		{name: "IPv4 loopback", host: "127.0.0.1:7171", want: true},
		{name: "IPv6 loopback with port", host: "[::1]:7171", want: true},
		{name: "IPv6 loopback without port", host: "[::1]", want: true},
		{name: "foreign domain", host: "attacker.example:7171", want: false},
		{name: "loopback name as subdomain", host: "localhost.attacker.example", want: false},
		{name: "LAN address", host: "192.168.8.20:7171", want: false},
		{name: "empty", host: "", want: false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			if got := isLocalHost(testCase.host); got != testCase.want {
				t.Errorf("isLocalHost(%q) = %v, want %v", testCase.host, got, testCase.want)
			}
		})
	}
}
