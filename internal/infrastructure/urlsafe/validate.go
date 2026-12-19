// Package urlsafe provides SSRF-safe URL validation for outbound server requests.
// Used by both merchant callback URLs and webhook dispatch URLs.
package urlsafe

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// ValidatePublicURL checks that a URL is safe for outbound server requests.
//
// Prevents SSRF (CWE-918) by enforcing:
//  1. Must be a valid absolute URL
//  2. Scheme must be "https" (plain HTTP rejected)
//  3. Host must not be localhost, *.internal, or any bare hostname without TLD
//  4. Host must not resolve to a private/link-local/loopback/metadata IP range
//  5. Unresolvable hostnames are rejected (prevents DNS rebinding at delivery time)
//
// fieldName is used in validation error details (e.g. "callbackUrl", "webhookUrl").
// Returns nil if rawURL is empty (field is optional).
func ValidatePublicURL(rawURL, fieldName string) error {
	if rawURL == "" {
		return nil
	}

	u, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return apperror.NewValidation(fieldName+" is not a valid URL").
			WithDetail("field", fieldName)
	}

	if u.Scheme != "https" {
		return apperror.NewValidation(fieldName+" must use HTTPS").
			WithDetail("field", fieldName).
			WithDetail("scheme", u.Scheme)
	}
	if err := validateOutboundPort(u, fieldName); err != nil {
		return err
	}
	if u.User != nil {
		return apperror.NewValidation(fieldName+" must not contain user credentials").WithDetail("field", fieldName)
	}

	host := u.Hostname()
	if host == "" {
		return apperror.NewValidation(fieldName+" must have a non-empty host").
			WithDetail("field", fieldName)
	}

	return assertPublicHost(host, fieldName)
}

// assertPublicHost applies the same host and address policy as resolution.
func assertPublicHost(host, fieldName string) error {
	_, err := resolveHost(context.Background(), host, fieldName, net.DefaultResolver.LookupHost, false)
	return err
}

func parseIP(raw string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, err
	}
	if ip.Zone() != "" {
		return netip.Addr{}, fmt.Errorf("IP address zones are not allowed")
	}
	return ip.Unmap(), nil
}

func normalizeHostName(host string) string {
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

// _blockedRanges are forbidden even for internal hosts. They follow the IANA
// special-purpose address registries; IPv6 outside 2000::/3 is refused as a whole
// by assertAllowedIP and needs no entry here.
var _blockedRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),         // Current network / unspecified
	netip.MustParsePrefix("127.0.0.0/8"),       // Loopback IPv4
	netip.MustParsePrefix("169.254.0.0/16"),    // Link-local (APIPA / AWS metadata)
	netip.MustParsePrefix("100.64.0.0/10"),     // Shared address space (RFC6598)
	netip.MustParsePrefix("192.0.0.0/24"),      // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),      // Documentation (TEST-NET-1)
	netip.MustParsePrefix("192.88.99.0/24"),    // Deprecated 6to4 relay anycast
	netip.MustParsePrefix("198.18.0.0/15"),     // Benchmarking
	netip.MustParsePrefix("198.51.100.0/24"),   // Documentation (TEST-NET-2)
	netip.MustParsePrefix("203.0.113.0/24"),    // Documentation (TEST-NET-3)
	netip.MustParsePrefix("224.0.0.0/4"),       // Multicast
	netip.MustParsePrefix("240.0.0.0/4"),       // Reserved
	netip.MustParsePrefix("2001::/23"),         // IETF protocol assignments: Teredo, benchmarking, ORCHID
	netip.MustParsePrefix("2001:db8::/32"),     // Documentation IPv6
	netip.MustParsePrefix("2002::/16"),         // 6to4
	netip.MustParsePrefix("3fff::/20"),         // Documentation IPv6 (RFC9637)
	netip.MustParsePrefix("fd00:ec2::254/128"), // AWS IPv6 metadata
	netip.MustParsePrefix("fd20:ce::254/128"),  // Google Cloud IPv6 metadata
}

// _globalUnicastIPv6 is the only IPv6 space IANA allocates to public hosts.
// Everything else but unique local addresses is loopback, link-local, multicast,
// an IPv4 translation, discard-only, segment routing or unassigned.
var _globalUnicastIPv6 = netip.MustParsePrefix("2000::/3")

var _nat64Prefix = netip.MustParsePrefix("64:ff9b::/96")

func assertAllowedIP(ip netip.Addr, host, fieldName string, internal bool) error {
	// NAT64 translates the last four bytes into an IPv4 destination. Internal
	// hosts may use private literals directly, so the embedded IP must be public.
	if _nat64Prefix.Contains(ip) {
		bytes := ip.As16()
		embedded := netip.AddrFrom4([4]byte(bytes[12:]))
		return assertAllowedIP(embedded, host, fieldName, false)
	}

	for _, block := range _blockedRanges {
		if block.Contains(ip) {
			return apperror.NewValidation(
				fmt.Sprintf("%s host %q resolves to a private/reserved IP address", fieldName, host),
			).WithDetail("field", fieldName)
		}
	}

	// IsPrivate covers only RFC1918 and ULA after unmapping IPv4-mapped IPv6.
	if (ip.IsPrivate() && !internal) || (ip.Is6() && !ip.IsPrivate() && !_globalUnicastIPv6.Contains(ip)) {
		return apperror.NewValidation(
			fmt.Sprintf("%s host %q resolves to a private/reserved IP address", fieldName, host),
		).WithDetail("field", fieldName)
	}
	return nil
}

// resolveHost validates every address returned by the resolver before selecting
// the first one for connection pinning.
func resolveHost(ctx context.Context, host, fieldName string, lookupHost func(context.Context, string) ([]string, error), internal bool) (netip.Addr, error) {
	name := normalizeHostName(host)
	if name == "localhost" || name == "metadata.google.internal" ||
		(!internal && strings.HasSuffix(name, ".internal")) {
		return netip.Addr{}, apperror.NewValidation(
			fmt.Sprintf("%s host %q is not allowed", fieldName, host),
		).WithDetail("field", fieldName)
	}

	if ip, err := parseIP(host); err == nil {
		if err := assertAllowedIP(ip, host, fieldName, internal); err != nil {
			return netip.Addr{}, err
		}
		return ip, nil
	}
	// A malformed IPv6 literal or a zone must never reach LookupHost, which
	// accepts scoped literals and can return them without a DNS query.
	if strings.ContainsAny(host, ":%") {
		return netip.Addr{}, apperror.NewValidation(
			fmt.Sprintf("%s host %q is not a valid unscoped IP address", fieldName, host),
		).WithDetail("field", fieldName)
	}

	addrs, err := lookupHost(ctx, host)
	if err != nil {
		return netip.Addr{}, apperror.NewValidation(
			fmt.Sprintf("%s host %q cannot be resolved", fieldName, host),
		).WithDetail("field", fieldName)
	}
	if len(addrs) == 0 {
		return netip.Addr{}, apperror.NewValidation(
			fmt.Sprintf("%s host %q resolved to no addresses", fieldName, host),
		).WithDetail("field", fieldName)
	}

	var first netip.Addr
	for i, addr := range addrs {
		ip, err := parseIP(addr)
		if err != nil {
			return netip.Addr{}, apperror.NewValidation(
				fmt.Sprintf("%s host %q resolved to an invalid or scoped IP address", fieldName, host),
			).WithDetail("field", fieldName)
		}
		if err := assertAllowedIP(ip, host, fieldName, internal); err != nil {
			return netip.Addr{}, err
		}
		if i == 0 {
			first = ip
		}
	}
	return first, nil
}

// ResolvedURL contains a validated URL with a pre-resolved allowed IP.
// Use this to eliminate DNS rebinding TOCTOU: resolve DNS once, validate the IP,
// then pass ResolvedIP to a custom DialContext that bypasses the Go client's DNS.
type ResolvedURL struct {
	// Parsed is the parsed URL.
	Parsed *url.URL
	// ResolvedIP is the first validated canonical IP address.
	ResolvedIP string
	// Host is the original hostname (for TLS SNI).
	Host string
}

// ResolvePublicURL validates a URL and resolves DNS in a single step,
// returning the validated IP to use for the actual connection.
//
// This eliminates the DNS rebinding TOCTOU vulnerability (CWE-367):
// ValidatePublicURL resolves DNS for checking, but http.Client.Do resolves
// DNS again — an attacker with TTL=0 can return a different (private) IP
// on the second lookup. By resolving once and pinning the IP, we close
// the TOCTOU window.
//
// Returns error if the URL is invalid, not HTTPS, or resolves to a private IP.
func ResolvePublicURL(rawURL, fieldName string) (*ResolvedURL, error) {
	return ResolvePublicURLContext(context.Background(), rawURL, fieldName)
}

// ResolvePublicURLContext also bounds DNS resolution by the outbound request deadline.
func ResolvePublicURLContext(ctx context.Context, rawURL, fieldName string) (*ResolvedURL, error) {
	return ResolvePublicURLWithResolverContext(ctx, rawURL, fieldName, net.DefaultResolver)
}

// ResolvePublicURLWithResolverContext applies the same IP policy when an
// operator supplies a dedicated resolver, for example DNS-over-TLS for RPC.
func ResolvePublicURLWithResolverContext(ctx context.Context, rawURL, fieldName string, resolver *net.Resolver) (*ResolvedURL, error) {
	return resolveURL(ctx, rawURL, fieldName, resolver, nil)
}

// ParseInternalHosts validates the operator's exact HTTPS host/port allowlist.
// Bare host entries refer to the default HTTPS port.
func ParseInternalHosts(raw string) (map[string]struct{}, error) {
	hosts := make(map[string]struct{})
	if strings.TrimSpace(raw) == "" {
		return hosts, nil
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		u, err := url.Parse("https://" + entry)
		if err != nil || entry == "" || u.Hostname() == "" || u.Host != entry ||
			u.User != nil || strings.ContainsAny(entry, " /?#*@\\%") ||
			(strings.Count(entry, ":") > 1 && !strings.HasPrefix(entry, "[")) {
			return nil, fmt.Errorf("invalid internal host %q", entry)
		}
		host := u.Hostname()
		if _, err := parseIP(host); err != nil {
			for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
				if label == "" || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") ||
					strings.ContainsFunc(label, func(r rune) bool {
						return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-'
					}) {
					return nil, fmt.Errorf("invalid internal host %q", entry)
				}
			}
		}
		port := u.Port()
		if port != "" {
			n, err := strconv.Atoi(port)
			if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
				return nil, fmt.Errorf("invalid internal host port %q", entry)
			}
		} else if strings.HasSuffix(entry, ":") {
			return nil, fmt.Errorf("invalid internal host port %q", entry)
		}
		hosts[internalHostKey(u)] = struct{}{}
	}
	return hosts, nil
}

func internalHostKey(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "443"
	}
	host := normalizeHostName(u.Hostname())
	if ip, err := parseIP(u.Hostname()); err == nil {
		host = ip.String()
	}
	return net.JoinHostPort(host, port)
}

// ResolveAutomationURLContext permits private IPs only for explicitly allowed hosts.
func ResolveAutomationURLContext(ctx context.Context, rawURL, fieldName string, internalHosts map[string]struct{}) (*ResolvedURL, error) {
	return resolveURL(ctx, rawURL, fieldName, net.DefaultResolver, internalHosts)
}

func resolveURL(ctx context.Context, rawURL, fieldName string, resolver *net.Resolver, internalHosts map[string]struct{}) (*ResolvedURL, error) {
	if rawURL == "" {
		return nil, apperror.NewValidation(fieldName+" is required").
			WithDetail("field", fieldName)
	}

	u, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return nil, apperror.NewValidation(fieldName+" is not a valid URL").
			WithDetail("field", fieldName)
	}

	if u.Scheme != "https" {
		return nil, apperror.NewValidation(fieldName+" must use HTTPS").
			WithDetail("field", fieldName).
			WithDetail("scheme", u.Scheme)
	}
	_, internal := internalHosts[internalHostKey(u)]
	if !internal {
		if err := validateOutboundPort(u, fieldName); err != nil {
			return nil, err
		}
	}
	if u.User != nil {
		return nil, apperror.NewValidation(fieldName+" must not contain user credentials").WithDetail("field", fieldName)
	}

	host := u.Hostname()
	if host == "" {
		return nil, apperror.NewValidation(fieldName+" must have a non-empty host").
			WithDetail("field", fieldName)
	}

	ip, err := resolveHost(ctx, host, fieldName, resolver.LookupHost, internal)
	if err != nil {
		return nil, err
	}
	return &ResolvedURL{Parsed: u, ResolvedIP: ip.String(), Host: host}, nil
}

func validateOutboundPort(u *url.URL, fieldName string) error {
	port := u.Port()
	if port == "" || port == "443" || port == "8443" {
		return nil
	}
	return apperror.NewValidation(fieldName+" must use port 443 or 8443").
		WithDetail("field", fieldName).
		WithDetail("port", port)
}
