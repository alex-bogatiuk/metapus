package urlsafe

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/net/dns/dnsmessage"
)

func TestPublicURLDNSHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	started := time.Now()
	_, err := ResolvePublicURLContext(ctx, "https://does-not-exist.metapus.example/", "url")
	require.Error(t, err)
	require.Less(t, time.Since(started), time.Second)
}

func TestDedicatedResolverPreservesPublicIPPolicy(t *testing.T) {
	for _, tt := range []struct {
		name    string
		ips     []net.IP
		allowed bool
	}{
		{"public", []net.IP{net.ParseIP("1.1.1.1")}, true},
		{"vpn fake IP", []net.IP{net.ParseIP("198.18.1.5")}, false},
		{"mixed public and private", []net.IP{net.ParseIP("1.1.1.1"), net.ParseIP("10.0.0.1")}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resolver := fixtureResolver(tt.ips)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			resolved, err := ResolvePublicURLWithResolverContext(ctx, "https://rpc.example/", "url", resolver)
			if tt.allowed {
				require.NoError(t, err)
				require.Equal(t, "1.1.1.1", resolved.ResolvedIP)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func fixtureResolver(ips []net.IP) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer func() { _ = server.Close() }()
			_ = server.SetDeadline(time.Now().Add(5 * time.Second))
			var prefix [2]byte
			if _, err := io.ReadFull(server, prefix[:]); err != nil {
				return
			}
			buf := make([]byte, binary.BigEndian.Uint16(prefix[:]))
			if _, err := io.ReadFull(server, buf); err != nil {
				return
			}
			var query dnsmessage.Message
			if query.Unpack(buf) != nil || len(query.Questions) != 1 {
				return
			}
			response := dnsmessage.Message{Header: dnsmessage.Header{ID: query.ID, Response: true, RecursionAvailable: true}, Questions: query.Questions}
			for _, ip := range ips {
				if v4 := ip.To4(); v4 != nil && query.Questions[0].Type == dnsmessage.TypeA {
					response.Answers = append(response.Answers, dnsmessage.Resource{
						Header: dnsmessage.ResourceHeader{Name: query.Questions[0].Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
						Body:   &dnsmessage.AResource{A: [4]byte(v4)},
					})
				}
				if v6 := ip.To16(); v6 != nil && ip.To4() == nil && query.Questions[0].Type == dnsmessage.TypeAAAA {
					response.Answers = append(response.Answers, dnsmessage.Resource{
						Header: dnsmessage.ResourceHeader{Name: query.Questions[0].Name, Type: dnsmessage.TypeAAAA, Class: dnsmessage.ClassINET, TTL: 60},
						Body:   &dnsmessage.AAAAResource{AAAA: [16]byte(v6)},
					})
				}
			}
			packed, err := response.Pack()
			if err != nil {
				return
			}
			binary.BigEndian.PutUint16(prefix[:], uint16(len(packed)))
			_, _ = server.Write(append(prefix[:], packed...))
		}()
		return client, nil
	}}
}

func TestInternalHosts(t *testing.T) {
	hosts, err := ParseInternalHosts(" Chat.Internal:9443, chat.example, localhost, metadata.google.internal, 169.254.169.254, 127.0.0.1, 10.1.2.3 ")
	require.NoError(t, err)
	resolver := fixtureResolver([]net.IP{net.ParseIP("10.1.2.3")})
	tests := []struct {
		name, address string
		hosts         map[string]struct{}
		want          bool
	}{
		{"private default", "https://chat.example", nil, false},
		{"allow internal", "https://CHAT.internal:9443/chat", hosts, true},
		{"default port", "https://chat.example", hosts, true},
		{"explicit default port", "https://chat.example:443", hosts, true},
		{"private literal", "https://10.1.2.3", hosts, true},
		{"other port", "https://chat.internal:8443", hosts, false},
		{"subdomain", "https://sub.chat.example", hosts, false},
		{"http", "http://chat.internal:9443", hosts, false},
		{"loopback name", "https://localhost", hosts, false},
		{"loopback IP", "https://127.0.0.1", hosts, false},
		{"metadata IP", "https://169.254.169.254", hosts, false},
		{"metadata name", "https://metadata.google.internal", hosts, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolved, err := resolveURL(t.Context(), tt.address, "url", resolver, tt.hosts)
			if tt.want {
				require.NoError(t, err)
				require.Equal(t, "10.1.2.3", resolved.ResolvedIP)
			} else {
				require.Error(t, err)
			}
		})
	}
	for _, ip := range []string{"127.0.0.1", "169.254.169.254", "0.0.0.0", "224.0.0.1"} {
		_, err := resolveURL(t.Context(), "https://chat.example", "url", fixtureResolver([]net.IP{net.ParseIP(ip)}), hosts)
		require.Error(t, err, "allowed name resolved to %s", ip)
	}
	ipv6Hosts, err := ParseInternalHosts("[fd00::1], [::1], [::], [ff02::1]")
	require.NoError(t, err)
	resolved, err := ResolveAutomationURLContext(t.Context(), "https://[fd00::1]", "url", ipv6Hosts)
	require.NoError(t, err)
	require.Equal(t, "fd00::1", resolved.ResolvedIP)
	for _, address := range []string{"https://[::1]", "https://[::]", "https://[ff02::1]"} {
		_, err := ResolveAutomationURLContext(t.Context(), address, "url", ipv6Hosts)
		require.Error(t, err)
	}

	_, err = ResolvePublicURL("https://10.1.2.3", "url")
	require.Error(t, err)
	_, err = ResolvePublicURLWithResolverContext(t.Context(), "https://chat.example", "url", resolver)
	require.Error(t, err)
}

func TestScopedAndMappedIPRejection(t *testing.T) {
	for _, tt := range []struct {
		address string
		host    string
	}{
		{"https://[::1%25lo0]/", "::1%lo0"},
		{"https://[fe80::1%25eth0]/", "fe80::1%eth0"},
		{"https://[::ffff:169.254.169.254%25eth0]/", "::ffff:169.254.169.254%eth0"},
		{"https://[::ffff:10.0.0.1%25eth0]/", "::ffff:10.0.0.1%eth0"},
		{"https://[::ffff:127.0.0.1]/", "::ffff:127.0.0.1"},
	} {
		t.Run(tt.host, func(t *testing.T) {
			_, err := ResolvePublicURLContext(t.Context(), tt.address, "url")
			require.Error(t, err)
			require.Error(t, ValidatePublicURL(tt.address, "url"))
			_, err = ResolveAutomationURLContext(t.Context(), tt.address, "url", nil)
			require.Error(t, err)

			// Even an explicitly supplied allowlist cannot authorize a scoped
			// literal or IPv4-mapped loopback.
			hosts := map[string]struct{}{net.JoinHostPort(tt.host, "443"): {}}
			if ip, err := parseIP(tt.host); err == nil {
				hosts[net.JoinHostPort(ip.String(), "443")] = struct{}{}
			} else {
				_, err := ParseInternalHosts("[" + tt.host + "]")
				require.Error(t, err)
			}
			_, err = ResolveAutomationURLContext(t.Context(), tt.address, "url", hosts)
			require.Error(t, err)

			// Neither a scoped literal nor mapped loopback should reach DNS.
			_, err = resolveHost(t.Context(), tt.host, "url", func(context.Context, string) ([]string, error) {
				t.Fatal("literal must be checked before LookupHost")
				return nil, nil
			}, true)
			require.Error(t, err)
		})
	}
}

func TestIPv6EmbeddedIPv4Policy(t *testing.T) {
	tests := []struct {
		host string
		want string
	}{
		{"64:ff9b::a9fe:a9fe", ""},
		{"64:ff9b::a00:1", ""},
		{"64:ff9b::101:101", "64:ff9b::101:101"},
		{"64:ff9b:1::1", ""},
		{"2002:101:101::1", ""},
		{"2001::1", ""},
		{"::101:101", ""},
		{"fec0::1", ""},
		{"fd00:ec2::254", ""},
		{"2606:4700:4700::1111", "2606:4700:4700::1111"},
		{"::ffff:1.1.1.1", "1.1.1.1"},
	}
	for _, tt := range tests {
		t.Run(tt.host, func(t *testing.T) {
			address := "https://[" + tt.host + "]/"
			hosts, err := ParseInternalHosts("[" + tt.host + "]")
			require.NoError(t, err)
			public, publicErr := ResolvePublicURLContext(t.Context(), address, "url")
			validationErr := ValidatePublicURL(address, "url")
			for _, allowlist := range []map[string]struct{}{nil, hosts} {
				resolved, err := ResolveAutomationURLContext(t.Context(), address, "url", allowlist)
				if tt.want == "" {
					require.Error(t, err)
					require.Nil(t, resolved)
				} else {
					require.NoError(t, err)
					require.Equal(t, tt.want, resolved.ResolvedIP)
				}
			}
			if tt.want == "" {
				require.Error(t, publicErr)
				require.Error(t, validationErr)
				require.Nil(t, public)
			} else {
				require.NoError(t, publicErr)
				require.NoError(t, validationErr)
				require.Equal(t, tt.want, public.ResolvedIP)
			}
		})
	}
}

func TestIPv6ResolverPolicy(t *testing.T) {
	hosts, err := ParseInternalHosts("chat.example")
	require.NoError(t, err)
	for _, tt := range []struct {
		give string
		want string
	}{
		{"2606:4700:4700:0:0:0:0:1111", "2606:4700:4700::1111"},
		{"64:ff9b::101:101", "64:ff9b::101:101"},
		{"64:ff9b::a9fe:a9fe", ""},
		{"64:ff9b::a00:1", ""},
		{"fd00:ec2::254", ""},
	} {
		t.Run(tt.give, func(t *testing.T) {
			resolver := fixtureResolver([]net.IP{net.ParseIP(tt.give)})
			for _, allowlist := range []map[string]struct{}{nil, hosts} {
				resolved, err := resolveURL(t.Context(), "https://chat.example", "url", resolver, allowlist)
				if tt.want == "" {
					require.Error(t, err)
					require.Nil(t, resolved)
				} else {
					require.NoError(t, err)
					require.Equal(t, tt.want, resolved.ResolvedIP)
				}
			}
		})
	}
}

func TestInternalHostCanonicalization(t *testing.T) {
	for _, host := range []string{"localhost.", "metadata.google.internal.", "chat.internal."} {
		t.Run(host, func(t *testing.T) {
			address := "https://" + host + "/"
			_, err := ResolvePublicURLContext(t.Context(), address, "url")
			require.Error(t, err)
			require.Error(t, ValidatePublicURL(address, "url"))
			_, err = ResolvePublicURLWithResolverContext(t.Context(), address, "url", fixtureResolver([]net.IP{net.ParseIP("1.1.1.1")}))
			require.Error(t, err)
			_, err = ResolveAutomationURLContext(t.Context(), address, "url", nil)
			require.Error(t, err)
			hosts, err := ParseInternalHosts(host)
			require.NoError(t, err)
			resolver := fixtureResolver([]net.IP{net.ParseIP("10.1.2.3")})
			result, err := resolveURL(t.Context(), address, "url", resolver, hosts)
			if host == "chat.internal." {
				require.NoError(t, err)
				require.Equal(t, "10.1.2.3", result.ResolvedIP)
			} else {
				require.Error(t, err)
				_, err := ResolveAutomationURLContext(t.Context(), address, "url", hosts)
				require.Error(t, err)
			}
		})
	}

	hosts, err := ParseInternalHosts("Chat.Internal:9443, [fd00:0::1], 10.0.0.1")
	require.NoError(t, err)
	equivalent, err := ParseInternalHosts("chat.internal.:9443, [fd00::1], [::ffff:10.0.0.1]")
	require.NoError(t, err)
	require.Equal(t, hosts, equivalent)
	resolver := fixtureResolver([]net.IP{net.ParseIP("10.1.2.3")})
	for _, address := range []string{"https://chat.internal.:9443", "https://CHAT.INTERNAL:9443"} {
		for _, allowlist := range []map[string]struct{}{hosts, equivalent} {
			resolved, err := resolveURL(t.Context(), address, "url", resolver, allowlist)
			require.NoError(t, err)
			require.Equal(t, "10.1.2.3", resolved.ResolvedIP)
		}
	}
	for _, tt := range []struct {
		address string
		want    string
	}{
		{"https://[fd00::1]", "fd00::1"},
		{"https://[fd00:0::1]", "fd00::1"},
		{"https://10.0.0.1", "10.0.0.1"},
		{"https://[::ffff:10.0.0.1]", "10.0.0.1"},
	} {
		for _, allowlist := range []map[string]struct{}{hosts, equivalent} {
			result, err := ResolveAutomationURLContext(t.Context(), tt.address, "url", allowlist)
			require.NoError(t, err)
			require.Equal(t, tt.want, result.ResolvedIP)
		}
		_, err := ResolvePublicURLContext(t.Context(), tt.address, "url")
		require.Error(t, err)
		require.Error(t, ValidatePublicURL(tt.address, "url"))
	}
}

func TestResolverAnswersFailClosed(t *testing.T) {
	tests := []struct {
		name string
		give []string
		want string
	}{
		{"canonical mapped", []string{"::ffff:1.1.1.1", "2606:4700:4700::1111"}, "1.1.1.1"},
		{"canonical IPv6", []string{"2606:4700:4700:0:0:0:0:1111"}, "2606:4700:4700::1111"},
		{"malformed first", []string{"not-an-IP", "1.1.1.1"}, ""},
		{"malformed later", []string{"1.1.1.1", "not-an-IP"}, ""},
		{"scoped first", []string{"2606:4700:4700::1111%eth0", "1.1.1.1"}, ""},
		{"scoped later", []string{"1.1.1.1", "fe80::1%eth0"}, ""},
		{"metadata", []string{"1.1.1.1", "fd00:ec2::254"}, ""},
		{"NAT64 private", []string{"1.1.1.1", "64:ff9b::a00:1"}, ""},
		{"NAT64 public", []string{"64:ff9b::101:101"}, "64:ff9b::101:101"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, internal := range []bool{false, true} {
				addr, err := resolveHost(t.Context(), "chat.example", "url", func(context.Context, string) ([]string, error) {
					return tt.give, nil
				}, internal)
				if tt.want == "" {
					require.Error(t, err)
					require.False(t, addr.IsValid())
				} else {
					require.NoError(t, err)
					require.Equal(t, tt.want, addr.String())
				}
			}
		})
	}
}

// The special-purpose ranges are refused for public and internal hosts alike,
// and the public addresses next to them are not.
func TestSpecialPurposeRanges(t *testing.T) {
	for _, tt := range []struct {
		name    string
		blocked []string
		allowed []string
	}{
		{"current network", []string{"0.0.0.0", "0.255.255.255"}, []string{"1.0.0.0"}},
		{"shared address space", []string{"100.64.0.0", "100.127.255.255"}, []string{"100.63.255.255", "100.128.0.0"}},
		{"IPv4 protocol assignments", []string{"192.0.0.0", "192.0.0.170", "192.0.0.255"}, []string{"191.255.255.255", "192.0.1.0"}},
		{"6to4 relay", []string{"192.88.99.0", "192.88.99.255"}, []string{"192.88.98.255", "192.88.100.0"}},
		{"benchmarking", []string{"198.18.0.0", "198.19.255.255"}, []string{"198.17.255.255", "198.20.0.0"}},
		{"multicast and reserved", []string{"224.0.0.0", "240.0.0.0", "255.255.255.255"}, []string{"223.255.255.255"}},
		{"unspecified, loopback and IPv4-compatible", []string{"::", "::1", "::a00:1"}, nil},
		{"IPv4-translated", []string{"::ffff:0:a00:1", "::ffff:0:a9fe:a9fe", "::ffff:0:101:101"}, nil},
		{"local-use NAT64", []string{"64:ff9b:1::", "64:ff9b:1:ffff:ffff:ffff:ffff:ffff"}, nil},
		{"discard-only and dummy", []string{"100::", "100::ffff:ffff:ffff:ffff", "100:0:0:1::1"}, nil},
		{"IPv6 protocol assignments", []string{"2001::", "2001:2::1", "2001:10::1", "2001:20::1", "2001:1ff:ffff:ffff:ffff:ffff:ffff:ffff"}, []string{"2001:200::", "2001:4860:4860::8888"}},
		{"IPv6 documentation", []string{"2001:db8::1", "3fff::", "3fff:fff:ffff:ffff:ffff:ffff:ffff:ffff"}, []string{"2001:db9::", "3fff:1000::"}},
		{"outside global unicast", []string{"1fff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "4000::", "5f00::1", "fe80::1", "fec0::1", "ff02::1"}, []string{"2000::", "3ffe:ffff:ffff:ffff:ffff:ffff:ffff:ffff"}},
		{"cloud metadata", []string{"169.254.169.254", "fd00:ec2::254", "fd20:ce::254"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, internal := range []bool{false, true} {
				check := func(host string) error {
					ip, err := parseIP(host)
					require.NoError(t, err)
					return assertAllowedIP(ip, host, "url", internal)
				}
				for _, host := range tt.blocked {
					require.Error(t, check(host), "%s, internal=%t", host, internal)
				}
				for _, host := range tt.allowed {
					require.NoError(t, check(host), "%s, internal=%t", host, internal)
				}
			}
		})
	}
	// Private space stays available to the hosts the operator allowed.
	for _, host := range []string{"10.0.0.1", "172.16.0.1", "192.168.0.1", "fc00::1", "fd00::1"} {
		ip, err := parseIP(host)
		require.NoError(t, err)
		require.Error(t, assertAllowedIP(ip, host, "url", false), host)
		require.NoError(t, assertAllowedIP(ip, host, "url", true), host)
	}
}
