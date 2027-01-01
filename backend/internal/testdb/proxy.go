package testdb

import (
	"net"
	"net/url"
	"sync"
	"testing"
)

// Proxy stands between a test and the real database, and can make the database look broken.
type Proxy struct {
	t        testing.TB
	database string // address of the real database
	address  string // address of the proxy, which stays the same

	mu       sync.Mutex
	listener net.Listener // nil while refusing connections
	conns    []net.Conn
	thawed   chan struct{}   // closed unless the proxy is frozen
	frozen   []chan struct{} // what Thaw has to close
}

// NewProxy starts a proxy that passes everything through. It returns the proxy and the URL to use
// instead of databaseURL. Connecting through it has the same time limit as in real use.
func NewProxy(t testing.TB, databaseURL string) (*Proxy, string) {
	t.Helper()

	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatalf("parse database URL: %v", err)
	}
	p := &Proxy{t: t, database: u.Host, address: "127.0.0.1:0", thawed: make(chan struct{})}
	close(p.thawed)
	p.listen()
	t.Cleanup(func() {
		p.Thaw()
		p.Refuse()
	})
	u.Host = p.address
	query := u.Query()
	query.Del("connect_timeout")
	u.RawQuery = query.Encode()
	return p, u.String()
}

// Refuse closes all connections and refuses new ones, like a stopped database.
func (p *Proxy) Refuse() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.listener != nil {
		p.listener.Close()
		p.listener = nil
	}
	for _, conn := range p.conns {
		conn.Close()
	}
	p.conns = nil
}

// Accept accepts connections again after Refuse.
func (p *Proxy) Accept() {
	p.t.Helper()
	p.listen()
}

// Freeze accepts connections but passes nothing on, like a database that hangs.
func (p *Proxy) Freeze() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.thawed = make(chan struct{})
	p.frozen = append(p.frozen, p.thawed)
}

// Thaw ends Freeze and passes on everything that was held back.
func (p *Proxy) Thaw() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, thawed := range p.frozen {
		close(thawed)
	}
	p.frozen = nil
}

// ThawNew ends Freeze only for what is sent from now on. Connections that were waiting for an answer
// never get one, like after a network failure.
func (p *Proxy) ThawNew() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.thawed = make(chan struct{})
	close(p.thawed)
}

func (p *Proxy) listen() {
	p.t.Helper()
	listener, err := net.Listen("tcp", p.address)
	if err != nil {
		p.t.Fatalf("start database proxy: %v", err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.listener = listener
	p.address = listener.Addr().String()
	go p.serve(listener)
}

func (p *Proxy) serve(listener net.Listener) {
	for {
		client, err := listener.Accept()
		if err != nil {
			return // closed by Refuse
		}
		server, err := net.Dial("tcp", p.database)
		if err != nil {
			client.Close()
			continue
		}
		p.mu.Lock()
		if p.listener != listener { // Refuse was called in the meantime
			client.Close()
			server.Close()
		}
		p.conns = append(p.conns, client, server)
		p.mu.Unlock()
		go p.pass(client, server)
		go p.pass(server, client)
	}
}

func (p *Proxy) pass(from, to net.Conn) {
	defer from.Close()
	defer to.Close()
	buffer := make([]byte, 32*1024)
	for {
		n, err := from.Read(buffer)
		p.mu.Lock()
		thawed := p.thawed
		p.mu.Unlock()
		<-thawed
		if _, writeErr := to.Write(buffer[:n]); writeErr != nil {
			return
		}
		if err != nil {
			return // io.EOF, or closed by Refuse
		}
	}
}
