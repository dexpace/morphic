// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docloader

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
)

// fakeDNS answers each A query for a name from answers, the next set of the
// name's list each time it is asked, the last repeating; every other query is
// answered with no address, and a name it does not hold as none. It is a
// resolver no test can leave the machine through.
type fakeDNS struct {
	mu      sync.Mutex
	answers map[string][][]netip.Addr
}

// resolver is a resolver asking d.
func (d *fakeDNS) resolver() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go d.serve(server)
		return client, nil
	}}
}

// serve answers the one query conn carries, framed as DNS over a stream is,
// and closes conn. It ends when the query is answered or conn fails.
func (d *fakeDNS) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	var size [2]byte
	if _, err := io.ReadFull(conn, size[:]); err != nil {
		return
	}
	query := make([]byte, binary.BigEndian.Uint16(size[:]))
	if _, err := io.ReadFull(conn, query); err != nil || len(query) < 12 {
		return
	}
	reply := d.answer(query)
	_, _ = conn.Write(binary.BigEndian.AppendUint16(nil, uint16(len(reply))))
	_, _ = conn.Write(reply)
}

// answer is the reply to query.
func (d *fakeDNS) answer(query []byte) []byte {
	end := 12
	var labels []string
	for end < len(query) && query[end] != 0 {
		n := int(query[end])
		labels = append(labels, string(query[end+1:end+1+n]))
		end += 1 + n
	}
	question := query[12 : end+5]
	qtype := binary.BigEndian.Uint16(query[end+1:])
	reply := append([]byte{query[0], query[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, question...)
	addrs, ok := d.next(strings.Join(labels, "."), qtype == 1)
	switch {
	case !ok:
		reply[3] = 0x83 // no such name
		return reply
	case qtype != 1:
		return reply
	}
	reply[7] = byte(len(addrs))
	for _, addr := range addrs {
		ip := addr.As4()
		reply = append(reply, 0xc0, 0x0c, 0, 1, 0, 1, 0, 0, 0, 0, 0, 4, ip[0], ip[1], ip[2], ip[3])
	}
	return reply
}

// next is the addresses name answers this time, taken from its list where
// take is set.
func (d *fakeDNS) next(name string, take bool) ([]netip.Addr, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list, ok := d.answers[strings.ToLower(name)]
	if !ok || len(list) == 0 {
		return nil, false
	}
	if take && len(list) > 1 {
		d.answers[strings.ToLower(name)] = list[1:]
	}
	return list[0], true
}

// TestDefault_ANameIsJudgedByTheAddressEachDialResolvesItTo pins that a name is
// judged where it is dialled, at the address it resolves to then: a name
// resolving to a public address and then to a private one is read once and
// refused the second time, a public name answered with a private address is
// refused, and no numeric spelling of a loopback address, whatever the
// resolver makes of it, is read, with the server asked nothing.
func TestDefault_ANameIsJudgedByTheAddressEachDialResolvesItTo(t *testing.T) {
	t.Parallel()
	srv := newProbeServer(t, false, nil)
	port := srv.port(t)
	loop := netip.MustParseAddr("127.0.0.1")
	a := netip.MustParseAddr
	dns := &fakeDNS{answers: map[string][][]netip.Addr{
		"rebind.example":   {{loop}, {a("127.0.0.2")}},
		"intranet.example": {{a("10.0.0.5")}},
		"0x7f.1":           {{a("127.0.0.3")}},
		"localhost":        {{a("127.0.0.4")}},
	}}
	served := netip.AddrPortFrom(loop, port)
	disk := Default{resolver: dns.resolver(), classify: func(ap netip.AddrPort) compilers.AddressSpace {
		if ap == served {
			return compilers.AddressSpacePublic
		}
		return spaceOf(ap.Addr())
	}}
	read := func(host string) (compilers.DocumentRead, error) {
		return disk.ReadDocument(t.Context(), compilers.DocumentRequest{
			Location: "http://" + net.JoinHostPort(host, srv.portString(t)) + "/x", MaxAddressSpace: compilers.AddressSpacePublic,
		})
	}

	got, err := read("rebind.example")
	require.NoError(t, err)
	assert.Equal(t, compilers.AddressSpacePublic, got.AddressSpace)
	_, err = read("rebind.example")
	require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace, "the second dial resolves to a loopback address")
	for _, host := range []string{"intranet.example", "0x7f.1", "localhost."} {
		_, err := read(host)
		require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace, host)
	}
	// Go's resolver reads a name of numeric labels alone as no domain name, and
	// a system resolver may read it as an address: either way nothing it names
	// is connected to unjudged.
	for _, host := range []string{"2130706433", "127.1", "0177.0.0.1"} {
		_, err := read(host)
		require.Error(t, err, host)
	}
	assert.EqualValues(t, 1, srv.requests.Load(), "the server was asked once, by the first read")
}

// portString is the server's port as a URL writes it.
func (p *probeServer) portString(t *testing.T) string {
	t.Helper()
	_, port, err := net.SplitHostPort(strings.TrimPrefix(p.URL, "http://"))
	require.NoError(t, err)
	return port
}

// TestDefault_EverySpellingOfALocalAddressIsRefusedToAPublicRead pins the dial
// bound with no classifier but the reader's own: a loopback or unspecified
// address however the URL writes it, with credentials or on any port, is
// refused to a read bounded to public addresses before it connects.
func TestDefault_EverySpellingOfALocalAddressIsRefusedToAPublicRead(t *testing.T) {
	t.Parallel()
	srv := newProbeServer(t, false, nil)
	port := srv.portString(t)
	for _, host := range []string{
		"127.0.0.1:" + port, "user:secret@127.0.0.1:" + port, "0.0.0.0:" + port, "[::]:" + port,
		"[::ffff:127.0.0.1]:" + port, "[::1]:" + port,
	} {
		_, err := Default{}.ReadDocument(t.Context(),
			compilers.DocumentRequest{Location: "http://" + host + "/x", MaxAddressSpace: compilers.AddressSpacePublic})
		require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace, host)
		var refused *compilers.DisallowedAddressError
		require.ErrorAs(t, err, &refused, host)
		assert.Equal(t, compilers.AddressSpaceLoopback, refused.Space, host)
	}
	assert.Zero(t, srv.conns.Load(), "nothing was connected to")
}

// TestDefault_ARedirectChainIsJudgedAtEachHopAndCapped pins that a chain of
// redirects ending on a private address is refused at its last hop, which is
// asked nothing, and that a read follows at most MaxRedirects of them, after
// the caller's own policy.
func TestDefault_ARedirectChainIsJudgedAtEachHopAndCapped(t *testing.T) {
	t.Parallel()
	last := newProbeServer(t, false, nil)
	middle := newProbeServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, last.URL, http.StatusFound)
	})
	first := newProbeServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, middle.URL, http.StatusFound)
	})
	spaces := map[uint16]compilers.AddressSpace{last.port(t): compilers.AddressSpacePrivate}
	_, err := guarded(nil, spaces).ReadDocument(t.Context(),
		compilers.DocumentRequest{Location: first.URL, MaxAddressSpace: compilers.AddressSpacePublic})
	require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace)
	assert.EqualValues(t, 1, middle.requests.Load())
	assert.Zero(t, last.requests.Load())

	var loop *probeServer
	loop = newProbeServer(t, false, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, loop.URL, http.StatusFound)
	})
	_, err = guarded(nil, nil).ReadDocument(t.Context(), compilers.DocumentRequest{Location: loop.URL})
	require.ErrorContains(t, err, "stopped after 10 redirects")
	assert.EqualValues(t, MaxRedirects+1, loop.requests.Load())

	refuse := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	_, err = guarded(refuse, nil).ReadDocument(t.Context(), compilers.DocumentRequest{Location: first.URL})
	require.ErrorContains(t, err, "302 Found", "the caller's own policy still applies")
}

// TestDefault_ACompressedResponseIsCountedAsItExpands pins that the byte limit
// holds what a response decompresses to, not what it sends.
func TestDefault_ACompressedResponseIsCountedAsItExpands(t *testing.T) {
	t.Parallel()
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, err := zw.Write(make([]byte, 1<<20))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	srv := newProbeServer(t, false, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(packed.Bytes())
	})
	require.Less(t, packed.Len(), 4096, "the body sent is far below the limit")

	_, err = Default{}.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL, Limit: 4096})

	require.ErrorIs(t, err, compilers.ErrDocumentTooLarge)
}

// TestDefault_AStalledReadEndsAtItsDeadline pins that a read through a caller's
// client keeps that client's own bound, a server that never answers failing
// the read once it passes, and that the default client is http's own, which
// sets none: whether a read is bounded in time by default is GitHub #1036's.
func TestDefault_AStalledReadEndsAtItsDeadline(t *testing.T) {
	t.Parallel()
	assert.Same(t, http.DefaultClient, Default{}.client())
	srv := newProbeServer(t, false, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })

	start := time.Now()
	_, err := Default{Client: &http.Client{Timeout: 50 * time.Millisecond}}.ReadDocument(t.Context(),
		compilers.DocumentRequest{Location: srv.URL, MaxAddressSpace: compilers.AddressSpaceLoopback})

	require.ErrorContains(t, err, "Client.Timeout exceeded")
	assert.Less(t, time.Since(start), 10*time.Second)
}

// TestTextSpace_ReadsANumberNoAddressSpellsAsLocal pins the spellings a URL
// parser takes for an IPv4 address and reads as none, a label that only looks
// hexadecimal, which a DNS name holds, and the IPv4 address NAT64's local-use
// prefix carries.
func TestTextSpace_ReadsANumberNoAddressSpellsAsLocal(t *testing.T) {
	t.Parallel()
	for _, host := range []string{"0x", "1.2.3.4.5", "1.2.3.256", "1.09", "a.0x1g"} {
		want := compilers.AddressSpaceLoopback
		if host == "a.0x1g" {
			want = compilers.AddressSpaceUnspecified
		}
		got, _ := textSpace(host)
		assert.Equal(t, want, got, host)
	}
	assert.Equal(t, compilers.AddressSpaceLoopback, spaceOf(netip.MustParseAddr("64:ff9b:1:7f00:0:100::")))
	assert.Equal(t, compilers.AddressSpacePrivate, spaceOf(netip.MustParseAddr("64:ff9b:1:a00:0:100::")), "10.0.0.1")
	assert.Equal(t, compilers.AddressSpacePublic, spaceOf(netip.MustParseAddr("64:ff9b:1:101:1:100::")), "1.1.1.1")
	assert.Equal(t, compilers.AddressSpacePrivate, spaceOf(netip.MustParseAddr("::7f00:1")), "IETF-reserved space")
}

// TestGuard_AnAddressItCannotReadIsRefusedToABoundedRead pins the control
// hook's own guard, which a dialer never reaches, handing it an address it
// resolved.
func TestGuard_AnAddressItCannotReadIsRefusedToABoundedRead(t *testing.T) {
	t.Parallel()
	guardValue := &guard{reach: compilers.AddressSpacePublic}
	require.ErrorIs(t, guardValue.control(t.Context(), "tcp", "not-an-address", nil), compilers.ErrDisallowedAddressSpace)
	guardValue.reach = compilers.AddressSpaceUnspecified
	assert.NoError(t, guardValue.control(t.Context(), "tcp", "not-an-address", nil))
}

// unicodeHosts are hosts net/http maps by IDNA before it uses them, each to
// a loopback name or address, which a ranking of their text alone would read
// as public names; and spellings of localhost's text a ranking must fold.
var unicodeHosts = []string{
	"\uff4docalhost", "127\u30020\u30020\u30021", "\u2460\u2461\u2466.0.0.1", "local\u200dhost",
	"localhost..", "LOCALHOST.",
}

// TestDefault_AReadThroughAProxyRanksWhatTheProxyWouldDial pins what a read
// through a proxy is judged by, bounded to public addresses: a name by every
// address the reader's resolver gives it, a host that is not ASCII, which
// net/http maps by IDNA, as not public, and a literal private address by
// itself, dialled directly rather than through the proxy. Only the name
// resolving to public addresses alone reaches the proxy.
func TestDefault_AReadThroughAProxyRanksWhatTheProxyWouldDial(t *testing.T) {
	t.Parallel()
	disk, proxy := proxied(t)
	a := netip.MustParseAddr
	disk.resolver = (&fakeDNS{answers: map[string][][]netip.Addr{
		"private.example": {{a("10.0.0.5")}},
		"mixed.example":   {{a("93.184.216.34"), a("10.0.0.5")}},
		"public.example":  {{a("93.184.216.34"), a("8.8.8.8")}},
	}}).resolver()
	read := func(host string) (compilers.DocumentRead, error) {
		return disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: "http://" + host + "/x", MaxAddressSpace: compilers.AddressSpacePublic})
	}
	for _, host := range append([]string{"private.example", "mixed.example", "10.0.0.5"}, unicodeHosts...) {
		_, err := read(host)
		require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace, host)
	}
	_, err := read("gone.example")
	require.ErrorIs(t, err, compilers.ErrUnverifiableAddressSpace, "a name resolving to nothing cannot be judged")
	assert.Zero(t, proxy.requests.Load(), "the proxy saw nothing")

	got, err := read("public.example")
	require.NoError(t, err)
	assert.Equal(t, "proxied", string(got.Data))
	assert.EqualValues(t, 1, proxy.requests.Load())

	got, err = disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: "http://gone.example/x"})
	require.NoError(t, err, "an unbounded read needs no answer of the resolver")
	assert.Equal(t, compilers.DocumentRead{Data: []byte("proxied")}, got, "and states neither space nor bound")
}

// TestDefault_AHostNetHTTPMapsIsJudgedWhereItIsDialled pins the direct path for
// the hosts net/http maps by IDNA: whatever it dials them as is judged at the
// dial, so none reaches a loopback server.
func TestDefault_AHostNetHTTPMapsIsJudgedWhereItIsDialled(t *testing.T) {
	t.Parallel()
	srv := newProbeServer(t, false, nil)
	dns := &fakeDNS{answers: map[string][][]netip.Addr{"localhost": {{netip.MustParseAddr("127.0.0.1")}}}}
	disk := Default{resolver: dns.resolver()}
	for _, host := range unicodeHosts {
		_, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{
			Location: "http://" + net.JoinHostPort(host, srv.portString(t)) + "/x", MaxAddressSpace: compilers.AddressSpacePublic,
		})
		require.Error(t, err, host)
	}
	assert.Zero(t, srv.conns.Load(), "nothing was connected to")
}

// TestDefault_AReadKeepsTheRouteItsTransportChose pins that the guard never
// changes a request's route: an unbounded read of a private address with a
// proxy set goes to the proxy, and nowhere else, ranked by the host it names;
// the same read bounded to public addresses is refused, asking nothing of
// anyone; and with no proxy set the read dials the host, judged there.
func TestDefault_AReadKeepsTheRouteItsTransportChose(t *testing.T) {
	t.Parallel()
	disk, proxy := proxied(t)

	got, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: "http://10.0.0.5/x"})
	require.NoError(t, err)
	assert.Equal(t, "proxied", string(got.Data), "the proxy the transport chose was asked")
	assert.Equal(t, compilers.AddressSpacePrivate, got.AddressSpace)
	assert.EqualValues(t, 1, proxy.requests.Load())

	_, err = disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: "http://10.0.0.5/x", MaxAddressSpace: compilers.AddressSpacePublic})
	require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace)
	assert.EqualValues(t, 1, proxy.requests.Load(), "the bounded read asked nothing")

	srv := newProbeServer(t, false, nil)
	got, err = Default{}.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL})
	require.NoError(t, err)
	assert.Equal(t, compilers.AddressSpaceLoopback, got.AddressSpace, "judged where it was dialled")
	assert.EqualValues(t, 1, srv.requests.Load())
}

// TestDefault_AReadLeavesNoConnectionOpen pins that the connection a read
// dialled is closed once the read ends, rather than left idle on a transport
// no later read uses.
func TestDefault_AReadLeavesNoConnectionOpen(t *testing.T) {
	t.Parallel()
	var closed atomic.Int64
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("document"))
	}))
	srv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateClosed {
			closed.Add(1)
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)

	_, err := Default{}.ReadDocument(t.Context(), compilers.DocumentRequest{Location: srv.URL})

	require.NoError(t, err)
	assert.Eventually(t, func() bool { return closed.Load() == 1 }, 5*time.Second, 5*time.Millisecond)
}

// numericHosts spell an IPv4 address in a form netip does not read as a
// literal, which a proxy may read otherwise than the guard: the first four
// loopback, the last two public.
var numericHosts = []string{"0177.0.0.1", "0x7f.1", "2130706433", "127.1", "134744072", "8.8.2056"}

// TestDefault_ABoundedReadThroughAProxyAdmitsALiteralOrADNSNameAlone pins that a
// read bounded to public addresses and sent through a proxy is judged only
// where the guard and the proxy read one address: a canonical literal, as
// itself, and a DNS name, by what it resolves to. A number spelled any other
// way is refused, whatever address it would read as, and asks the proxy
// nothing; with no proxy, the same spellings are judged at the dial, and the
// resolver here reads none of them as an address.
func TestDefault_ABoundedReadThroughAProxyAdmitsALiteralOrADNSNameAlone(t *testing.T) {
	t.Parallel()
	disk, proxy := proxied(t)
	bounded := func(diskValue Default, host string) (compilers.DocumentRead, error) {
		return diskValue.ReadDocument(t.Context(), compilers.DocumentRequest{Location: "http://" + host + "/x", MaxAddressSpace: compilers.AddressSpacePublic})
	}
	for _, host := range append(numericHosts, "10.0.0.5", "a_b.example", "-a.example", ".", strings.Repeat("a.", 127)+"aa") {
		_, err := bounded(disk, host)
		require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace, host)
	}
	assert.Zero(t, proxy.requests.Load(), "the proxy saw nothing")
	got, err := bounded(disk, "93.184.216.34")
	require.NoError(t, err)
	assert.Equal(t, "proxied", string(got.Data))
	assert.EqualValues(t, 1, proxy.requests.Load())

	srv := newProbeServer(t, false, nil)
	direct := Default{resolver: (&fakeDNS{}).resolver()}
	for _, host := range numericHosts {
		_, err := bounded(direct, net.JoinHostPort(host, srv.portString(t)))
		require.ErrorContains(t, err, "no such host", host)
	}
	assert.Zero(t, srv.conns.Load())
}

// TestDefault_AReadRefusedOneAddressOfANameFailsAsRefused pins that a bounded
// read of a name whose addresses are one refused and one that fails otherwise
// fails with ErrDisallowedAddressSpace, whichever error the dialler met first, so the
// failure stays the asker's alone: an unbounded read of the same name is
// answered by the address the bounded one was refused.
func TestDefault_AReadRefusedOneAddressOfANameFailsAsRefused(t *testing.T) {
	t.Parallel()
	srv := newProbeServer(t, false, nil)
	served := netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), srv.port(t))
	// 127.0.0.2 has no server: the dial to it is refused, or, where the
	// loopback holds 127.0.0.1 alone, stalls until the client's deadline.
	dns := &fakeDNS{answers: map[string][][]netip.Addr{
		"mixed.example": {{served.Addr(), netip.MustParseAddr("127.0.0.2")}},
	}}
	disk := Default{Client: &http.Client{Timeout: 300 * time.Millisecond}, resolver: dns.resolver(),
		classify: func(ap netip.AddrPort) compilers.AddressSpace {
			if ap == served {
				return compilers.AddressSpacePrivate
			}
			return compilers.AddressSpacePublic
		}}
	at := "http://mixed.example:" + srv.portString(t) + "/x"

	_, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: at, MaxAddressSpace: compilers.AddressSpacePublic})
	require.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace)
	assert.Zero(t, srv.requests.Load(), "the refused address was asked nothing")

	got, err := disk.ReadDocument(t.Context(), compilers.DocumentRequest{Location: at})
	require.NoError(t, err)
	assert.Equal(t, compilers.AddressSpacePrivate, got.AddressSpace)
}

// TestSpaceOf_RanksEveryPrivatePrefixPrivate pins the ranges spaceOf reads
// as private beside netip's own predicates, listed here apart from
// privatePrefixes so a range dropped from it reddens, each read at an
// address inside it, and a multicast address outside the link-local scope.
func TestSpaceOf_RanksEveryPrivatePrefixPrivate(t *testing.T) {
	t.Parallel()
	want := []string{"100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "240.0.0.0/4", "fec0::/10", "2001::/32", "2001:db8::/32", "::/8"}
	got := make([]string, len(privatePrefixes))
	for i, p := range privatePrefixes {
		got[i] = p.String()
	}
	assert.Equal(t, want, got)
	for _, prefix := range want {
		addr := netip.MustParsePrefix(prefix).Addr().Next().Next()
		assert.Equal(t, compilers.AddressSpacePrivate, spaceOf(addr), "%s in %s", addr, prefix)
	}
	assert.Equal(t, compilers.AddressSpacePrivate, spaceOf(netip.MustParseAddr("239.1.1.1")), "multicast")
	assert.Equal(t, compilers.AddressSpacePublic, spaceOf(netip.MustParseAddr("192.0.3.1")), "past 192.0.2.0/24")
}

// TestGuard_AFailureAfterARefusedAddressCarriesTheRefusal pins what a read
// whose name resolves to several addresses fails with when the guard refused
// one and the dialler then failed on another: the other address's failure,
// joined to the refusal, so the read is the asker's failure alone; a failure
// that is a refusal already, or one with none before it, passes as it is.
func TestGuard_AFailureAfterARefusedAddressCarriesTheRefusal(t *testing.T) {
	t.Parallel()
	refused := errors.New("connect: connection refused")
	guardValue := &guard{}
	assert.Same(t, refused, guardValue.failed(refused), "no address was refused")
	past := &compilers.DisallowedAddressError{Address: "10.0.0.5:80", Space: compilers.AddressSpacePrivate}
	guardValue.refused.Store(past)
	got := guardValue.failed(refused)
	require.ErrorIs(t, got, refused)
	refusal, ok := errors.AsType[*compilers.DisallowedAddressError](got)
	require.True(t, ok)
	assert.Same(t, past, refusal, "the refusal names the address refused")
	assert.Same(t, past, guardValue.failed(past), "a refusal passes as it is")
	assert.Same(t, refused, (*guard)(nil).failed(refused), "an unjudged read's failure passes as it is")
}
