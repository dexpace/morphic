// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docloader

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
)

// probeServer is a test server that counts the requests it was asked and the
// connections it accepted, and the space the classifier places it in.
type probeServer struct {
	*httptest.Server
	requests, conns atomic.Int64
}

// newProbeServer starts a server answering handle, or "document" where it is
// nil.
func newProbeServer(t *testing.T, useTLS bool, handle http.HandlerFunc) *probeServer {
	t.Helper()
	probeServerValue := &probeServer{}
	if handle == nil {
		handle = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("document")) }
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probeServerValue.requests.Add(1)
		handle(w, r)
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			probeServerValue.conns.Add(1)
		}
	}
	if useTLS {
		srv.StartTLS()
	} else {
		srv.Start()
	}
	t.Cleanup(srv.Close)
	probeServerValue.Server = srv
	return probeServerValue
}

// port is the port the server listens on.
func (p *probeServer) port(t *testing.T) uint16 {
	t.Helper()
	u, err := url.Parse(p.URL)
	require.NoError(t, err)
	ap, err := netip.ParseAddrPort(u.Host)
	require.NoError(t, err)
	return ap.Port()
}

// placing is a classifier giving the given ports the given spaces, as two ports
// of 127.0.0.1 cannot differ in space by themselves; any other address is
// public.
func placing(spaces map[uint16]compilers.AddressSpace) func(netip.AddrPort) compilers.AddressSpace {
	return func(ap netip.AddrPort) compilers.AddressSpace {
		if addressSpace, ok := spaces[ap.Port()]; ok {
			return addressSpace
		}
		return compilers.AddressSpacePublic
	}
}

// guarded is a Default over client whose guard classifies by placing. The field
// the classifier is handed in is the one seam this file assumes: classify, on
// Default.
func guarded(client *http.Client, spaces map[uint16]compilers.AddressSpace) Default {
	return Default{Client: client, classify: placing(spaces)}
}

// TestDefault_ABoundedReadIsJudgedBeforeAnythingIsRequested pins the dial bound:
// a read whose reach is public to a server placed at a private address fails
// with ErrDisallowedAddressSpace and the server is asked nothing; read as far as private,
// or with no bound, it returns the bytes and the space the address answered
// from, which an unbounded read states too.
func TestDefault_ABoundedReadIsJudgedBeforeAnythingIsRequested(t *testing.T) {
	t.Parallel()
	srv := newProbeServer(t, false, nil)
	disk := guarded(nil, map[uint16]compilers.AddressSpace{srv.port(t): compilers.AddressSpacePrivate})

	got, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL, MaxAddressSpace: compilers.AddressSpacePublic})
	require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace)
	past, ok := errors.AsType[*compilers.DisallowedAddressError](err)
	require.True(t, ok, "the refusal names the address and its space")
	assert.Equal(t, compilers.AddressSpacePrivate, past.Space)
	assert.NotContains(t, err.Error(), past.Address+": "+past.Address, "the dial names its address once")
	assert.Empty(t, got.Data)
	assert.Zero(t, srv.requests.Load(), "the address was refused before the request was sent")

	for _, reach := range []compilers.AddressSpace{compilers.AddressSpacePrivate, compilers.AddressSpaceUnspecified} {
		got, err = disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL, MaxAddressSpace: reach})
		require.NoError(t, err, "reach %d", reach)
		assert.Equal(t, "document", string(got.Data), "reach %d", reach)
		assert.Equal(t, compilers.AddressSpacePrivate, got.AddressSpace, "reach %d: the read states where it was answered from", reach)
		assert.Equal(t, got.AddressSpace, got.MaxDialedSpace, "reach %d: a direct dial bounds the read where it answered", reach)
	}
	assert.EqualValues(t, 2, srv.requests.Load())
}

// TestDefault_ARedirectIsADialJudgedAtItsOwnAddress pins that each hop is judged:
// a public server redirecting to a private one is refused at the second hop
// with the second server asked nothing, and a private one redirecting to a
// public one, read as far as private, states the space of the address that
// answered and the private one as its bound.
func TestDefault_ARedirectIsADialJudgedAtItsOwnAddress(t *testing.T) {
	t.Parallel()
	var target atomic.Pointer[string]
	a := newProbeServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		if to := target.Load(); to != nil {
			http.Redirect(w, r, *to, http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("document"))
	})
	b := newProbeServer(t, false, nil)
	spaces := map[uint16]compilers.AddressSpace{a.port(t): compilers.AddressSpacePublic, b.port(t): compilers.AddressSpacePrivate}

	target.Store(&b.URL)
	_, err := guarded(nil, spaces).ReadDocument(t.Context(),
		compilers.DocumentRequest{Location: a.URL, MaxAddressSpace: compilers.AddressSpacePublic})
	require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace)
	assert.EqualValues(t, 1, a.requests.Load(), "the first hop was dialled and asked")
	assert.Zero(t, b.requests.Load(), "the second was refused unasked")

	back := newProbeServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, a.URL, http.StatusFound)
	})
	target.Store(nil)
	spaces[back.port(t)] = compilers.AddressSpacePrivate
	got, err := guarded(nil, spaces).ReadDocument(t.Context(),
		compilers.DocumentRequest{Location: back.URL, MaxAddressSpace: compilers.AddressSpacePrivate})
	require.NoError(t, err)
	assert.Equal(t, compilers.AddressSpacePublic, got.AddressSpace, "the address that answered, not the one asked first")
	assert.Equal(t, compilers.AddressSpacePrivate, got.MaxDialedSpace, "the most private address a hop dialled")
}

// TestDefault_ARedirectedReadIsBoundedByEveryHop pins what a read redirected
// from a more private address states: the space of the address that answered,
// and as its bound the most private address any hop dialled, so a document a
// loopback server redirects to a public one is never ranked as a public
// target. A hop a proxy dialled by a name, unjudged, leaves the read stating
// neither, as its bound is then out of sight.
func TestDefault_ARedirectedReadIsBoundedByEveryHop(t *testing.T) {
	t.Parallel()
	public := newProbeServer(t, false, nil)
	local := newProbeServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, public.URL, http.StatusFound)
	})
	spaces := map[uint16]compilers.AddressSpace{public.port(t): compilers.AddressSpacePublic, local.port(t): compilers.AddressSpaceLoopback}
	got, err := guarded(nil, spaces).ReadDocument(t.Context(), compilers.DocumentRequest{Location: local.URL})
	require.NoError(t, err)
	assert.Equal(t, compilers.AddressSpacePublic, got.AddressSpace, "the address that answered")
	assert.Equal(t, compilers.AddressSpaceLoopback, got.MaxDialedSpace, "the loopback hop bounds the read")

	proxy := newProbeServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, public.URL, http.StatusFound)
	})
	proxyURL, err := url.Parse(proxy.URL)
	require.NoError(t, err)
	tr := &http.Transport{Proxy: func(r *http.Request) (*url.URL, error) {
		if r.URL.Hostname() == "name.example" {
			return proxyURL, nil
		}
		return nil, nil
	}}
	t.Cleanup(tr.CloseIdleConnections)
	got, err = guarded(&http.Client{Transport: tr}, spaces).ReadDocument(t.Context(),
		compilers.DocumentRequest{Location: "http://name.example/x"})
	require.NoError(t, err)
	assert.Equal(t, "document", string(got.Data), "the proxy's redirect was followed directly")
	assert.Equal(t, compilers.AddressSpaceUnspecified, got.AddressSpace, "a hop out of sight leaves the read unranked")
	assert.Equal(t, compilers.AddressSpaceUnspecified, got.MaxDialedSpace, "a hop out of sight leaves the read unbounded")
}

// TestDefault_NoConnectionIsKeptBetweenReads pins that the guard judges every
// read at its own dial: two bounded reads of one server open two connections,
// and a bounded read after an unbounded one of a private server is refused
// without riding the connection the first opened.
func TestDefault_NoConnectionIsKeptBetweenReads(t *testing.T) {
	t.Parallel()
	pub := newProbeServer(t, false, nil)
	disk := guarded(nil, map[uint16]compilers.AddressSpace{pub.port(t): compilers.AddressSpacePublic})
	for range 2 {
		_, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: pub.URL, MaxAddressSpace: compilers.AddressSpacePublic})
		require.NoError(t, err)
	}
	assert.EqualValues(t, 2, pub.conns.Load(), "one connection per read")

	priv := newProbeServer(t, false, nil)
	disk = guarded(nil, map[uint16]compilers.AddressSpace{priv.port(t): compilers.AddressSpacePrivate})
	_, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: priv.URL})
	require.NoError(t, err)
	require.EqualValues(t, 1, priv.conns.Load())
	_, err = disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: priv.URL, MaxAddressSpace: compilers.AddressSpacePublic})
	require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace)
	assert.EqualValues(t, 1, priv.conns.Load(), "the refused read dialled nothing and rode nothing")
	assert.EqualValues(t, 1, priv.requests.Load(), "the server saw the first read only")
}

// TestSpaceOf_RanksAnAddressByHowPrivateItIs pins the classification, with an
// IPv4 address mapped or embedded in IPv6 ranked as the IPv4 address is.
func TestSpaceOf_RanksAnAddressByHowPrivateItIs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		want  compilers.AddressSpace
		addrs []string
	}{
		{compilers.AddressSpaceLoopback, []string{"127.0.0.1", "::1", "0.0.0.0", "::", "0.1.2.3", "::ffff:127.0.0.1", "64:ff9b::7f00:1", "::ffff:0.1.2.3"}},
		{compilers.AddressSpacePrivate, []string{"10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1",
			"fe80::1", "fc00::1", "fec0::1", "224.0.0.1", "ff02::1", "255.255.255.255", "198.18.0.1", "192.0.2.1",
			"2001:db8::1", "::ffff:10.0.0.1", "::ffff:100.64.0.1", "::ffff:198.18.0.1", "64:ff9b::a00:1", "2002:a00:1::"}},
		{compilers.AddressSpacePublic, []string{"8.8.8.8", "2606:4700::1", "172.32.0.1", "100.128.0.1", "64:ff9b::808:808"}},
	}
	for _, tc := range tests {
		for _, a := range tc.addrs {
			assert.Equal(t, tc.want, spaceOf(netip.MustParseAddr(a)), a)
		}
	}
}

// proxied is a Default reading through a proxy that answers every request with
// "proxied" and counts them, resolving name.example to a public address.
func proxied(t *testing.T) (Default, *probeServer) {
	t.Helper()
	proxy := newProbeServer(t, false, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("proxied")) })
	proxyURL, err := url.Parse(proxy.URL)
	require.NoError(t, err)
	tr := &http.Transport{Proxy: http.ProxyURL(proxyURL)}
	t.Cleanup(tr.CloseIdleConnections)
	dns := &fakeDNS{answers: map[string][][]netip.Addr{"name.example": {{netip.MustParseAddr("93.184.216.34")}}}}
	return Default{Client: &http.Client{Transport: tr}, resolver: dns.resolver()}, proxy
}

// TestDefault_AReadThroughAProxyIsJudgedByTheHostTheURLWrites pins that the
// dial being the proxy's, the host is judged, in every spelling of an address
// a URL parser takes, and a name by the addresses it resolves to. A refused
// host is never sent to the proxy.
func TestDefault_AReadThroughAProxyIsJudgedByTheHostTheURLWrites(t *testing.T) {
	t.Parallel()
	disk, proxy := proxied(t)
	for _, refused := range []string{
		"http://10.0.0.5/x", "http://localhost/x", "http://LOCALHOST./x", "http://127.1/x", "http://0177.0.0.1/x",
		"http://2130706433/x", "http://0x7f.1/x", "http://[::ffff:10.0.0.1]/x", "http://a.localhost/x",
	} {
		_, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: refused, MaxAddressSpace: compilers.AddressSpacePublic})
		assert.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace, refused)
	}
	assert.Zero(t, proxy.requests.Load(), "the proxy saw nothing")

	got, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: "http://name.example/x", MaxAddressSpace: compilers.AddressSpacePublic})
	require.NoError(t, err)
	assert.Equal(t, "proxied", string(got.Data))
	assert.Equal(t, compilers.AddressSpaceUnspecified, got.AddressSpace, "the address the proxy dialled is out of sight")
	assert.Equal(t, compilers.AddressSpacePublic, got.MaxDialedSpace, "a name resolving to public addresses alone is bounded there")
}

// TestTextSpace_ReadsAHostAsTheGuardDoes pins the guard's reading of a
// host's text, which a proxied read and a document Memory holds at a URL are
// both ranked by: an address as that address, a number spelled as no
// canonical literal in any base, a host no DNS name spells and localhost as
// local, and a DNS name as saying nothing.
func TestTextSpace_ReadsAHostAsTheGuardDoes(t *testing.T) {
	t.Parallel()
	tests := map[string]compilers.AddressSpace{
		"10.0.0.5": compilers.AddressSpacePrivate, "localhost": compilers.AddressSpaceLoopback, "LOCALHOST.": compilers.AddressSpaceLoopback,
		"a.localhost": compilers.AddressSpaceLoopback, "127.1": compilers.AddressSpaceLoopback, "0177.0.0.1": compilers.AddressSpaceLoopback,
		"2130706433": compilers.AddressSpaceLoopback, "0x7f.1": compilers.AddressSpaceLoopback, "::ffff:10.0.0.1": compilers.AddressSpacePrivate,
		"1.1.1.1": compilers.AddressSpacePublic, "1.1": compilers.AddressSpaceLoopback, "999.1": compilers.AddressSpaceLoopback,
		"a_b.example": compilers.AddressSpaceLoopback, "Name.Example.": compilers.AddressSpaceUnspecified, "a..b": compilers.AddressSpaceLoopback,
		"127.0.0.0xff": compilers.AddressSpaceLoopback, "1.2.3.4.0": compilers.AddressSpaceLoopback, "1.256.3.4": compilers.AddressSpaceLoopback,
		"0x": compilers.AddressSpaceLoopback, "ab.c-": compilers.AddressSpaceLoopback, strings.Repeat("a", 64) + ".example": compilers.AddressSpaceLoopback,
		strings.Repeat("a.", 127) + "aa": compilers.AddressSpaceLoopback,
	}
	for host, want := range tests {
		got, said := textSpace(host)
		assert.Equal(t, want, got, host)
		assert.Equal(t, want != compilers.AddressSpaceUnspecified, said, host)
	}
}

// roundTripperFunc is an http.RoundTripper that is a function.
type roundTripperFunc func(*http.Request) (*http.Response, error)

// RoundTrip implements http.RoundTripper.
func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// TestDefault_AReadThroughATransportItCannotHookFailsBeforeDialling pins that a
// caller's own dialer, of any of the four kinds, or a transport that is not an
// *http.Transport, is one the guard cannot judge: a bounded read through it
// fails with ErrUnverifiableAddressSpace with nothing called and nothing dialled, and
// an unbounded read goes through it as it would, stating no space.
func TestDefault_AReadThroughATransportItCannotHookFailsBeforeDialling(t *testing.T) {
	t.Parallel()
	srv := newProbeServer(t, true, nil)
	base, ok := srv.Client().Transport.(*http.Transport)
	require.True(t, ok, "the test server's client trusts its certificate through an *http.Transport")
	pool := base.TLSClientConfig
	var calls atomic.Int64
	plain := func(ctx context.Context, network, addr string) (net.Conn, error) {
		calls.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	secure := func(ctx context.Context, network, addr string) (net.Conn, error) {
		calls.Add(1)
		return (&tls.Dialer{Config: pool}).DialContext(ctx, network, addr)
	}
	secureNoContext := func(network, addr string) (net.Conn, error) { return secure(context.Background(), network, addr) }
	plainNoContext := func(network, addr string) (net.Conn, error) { return plain(context.Background(), network, addr) }

	// The deprecated Dial and DialTLS are set by name: a typed assignment
	// would draw the deprecation, and they are what the guard must refuse.
	withField := func(field string, fn any) *http.Transport {
		tr := &http.Transport{TLSClientConfig: pool}
		reflect.ValueOf(tr).Elem().FieldByName(field).Set(reflect.ValueOf(fn))
		return tr
	}
	transports := map[string]http.RoundTripper{
		"a round tripper": roundTripperFunc(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, errors.New("not to be called")
		}),
		"DialTLSContext": &http.Transport{TLSClientConfig: pool, DialTLSContext: secure},
		"DialContext":    &http.Transport{TLSClientConfig: pool, DialContext: plain},
		"DialTLS":        withField("DialTLS", secureNoContext),
		"Dial":           withField("Dial", plainNoContext),
	}
	for name, rt := range transports {
		disk := guarded(&http.Client{Transport: rt}, map[uint16]compilers.AddressSpace{srv.port(t): compilers.AddressSpacePrivate})
		calls.Store(0)
		conns := srv.conns.Load()

		_, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL, MaxAddressSpace: compilers.AddressSpacePublic})
		require.ErrorIs(t, err, compilers.ErrUnverifiableAddressSpace, name)
		assert.Zero(t, calls.Load(), "%s: the transport was not called", name)
		assert.Equal(t, conns, srv.conns.Load(), "%s: nothing was dialled", name)

		if name == "a round tripper" {
			continue
		}
		got, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL})
		require.NoError(t, err, name)
		assert.Equal(t, "document", string(got.Data), name)
		assert.Equal(t, compilers.AddressSpaceUnspecified, got.AddressSpace, "%s: an unbounded read through it states no space", name)
		assert.Positive(t, calls.Load(), "%s: the caller's own transport was used", name)
	}
}

// TestDefault_ADefaultTransportWithATLSDialerOfItsOwnIsNotHooked pins that a
// process-wide default transport carrying a TLS dialer of the process's own,
// which net/http dials https through in preference to the guard's, is one the
// guard cannot judge: a bounded read through the default client fails with
// ErrUnverifiableAddressSpace, and the dialer and the server are not reached. It runs
// alone, as it swaps http.DefaultTransport.
func TestDefault_ADefaultTransportWithATLSDialerOfItsOwnIsNotHooked(t *testing.T) {
	srv := newProbeServer(t, true, nil)
	base, ok := srv.Client().Transport.(*http.Transport)
	require.True(t, ok, "the test server's client trusts its certificate through an *http.Transport")
	var calls atomic.Int64
	tr := &http.Transport{TLSClientConfig: base.TLSClientConfig,
		DialTLSContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			calls.Add(1)
			return (&tls.Dialer{Config: base.TLSClientConfig}).DialContext(ctx, network, addr)
		}}
	old := http.DefaultTransport
	http.DefaultTransport = tr
	t.Cleanup(func() { http.DefaultTransport = old })

	disk := guarded(nil, map[uint16]compilers.AddressSpace{srv.port(t): compilers.AddressSpacePrivate})
	_, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL, MaxAddressSpace: compilers.AddressSpacePublic})

	require.ErrorIs(t, err, compilers.ErrUnverifiableAddressSpace)
	assert.Zero(t, calls.Load(), "the process's TLS dialer was not called")
	assert.Zero(t, srv.requests.Load(), "the server was asked nothing")
}

// TestDefault_AProxiedReadStatesNoSpaceItCannotSee pins what a read through a
// proxy states: a name's dialled address is out of sight, so no space, the
// rank of the document as a referrer; a bounded read the bound it judged the
// name at; an unbounded one, which asks the resolver nothing, no bound; and a
// literal address, which the proxy dials as written, its space as both.
func TestDefault_AProxiedReadStatesNoSpaceItCannotSee(t *testing.T) {
	t.Parallel()
	disk, _ := proxied(t)
	disk.resolver = (&fakeDNS{answers: map[string][][]netip.Addr{
		"private.example": {{netip.MustParseAddr("10.0.0.5")}},
	}}).resolver()
	read := func(location string, reach compilers.AddressSpace) compilers.DocumentRead {
		got, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: location, MaxAddressSpace: reach})
		require.NoError(t, err, location)
		return got
	}
	unasked := Default{Client: disk.Client, resolver: &net.Resolver{PreferGo: true,
		Dial: func(context.Context, string, string) (net.Conn, error) {
			t.Error("an unbounded read asked the resolver")
			return nil, errors.New("not to be asked")
		}}}
	got, err := unasked.ReadDocument(t.Context(), compilers.DocumentRequest{Location: "http://private.example/x"})
	require.NoError(t, err)
	assert.Equal(t, compilers.DocumentRead{Data: []byte("proxied")}, got, "a name read unbounded states nothing")

	got = read("http://private.example/x", compilers.AddressSpacePrivate)
	assert.Equal(t, compilers.AddressSpaceUnspecified, got.AddressSpace)
	assert.Equal(t, compilers.AddressSpacePrivate, got.MaxDialedSpace)
	for _, reach := range []compilers.AddressSpace{compilers.AddressSpaceUnspecified, compilers.AddressSpacePrivate} {
		got = read("http://10.0.0.5/x", reach)
		assert.Equal(t, compilers.AddressSpacePrivate, got.AddressSpace, "a literal is dialled as written")
		assert.Equal(t, compilers.AddressSpacePrivate, got.MaxDialedSpace)
	}
}
