// Package remote implements store interfaces backed by gRPC calls
// to a contextdb server. Used by ModeRemote.
package remote

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

const serviceName = "contextdb.v1.ContextDB"

// Options configures authentication and TLS for a remote gRPC client.
type Options struct {
	AuthToken  string
	UseTLS     bool
	CACertFile string
}

// Client holds a gRPC connection to a contextdb server.
type Client struct {
	conn *grpc.ClientConn
}

// NewClient connects to a contextdb gRPC server at addr using default options.
func NewClient(ctx context.Context, addr string) (*Client, error) {
	return NewClientWithOptions(ctx, addr, Options{})
}

// NewClientWithOptions connects to a contextdb gRPC server with optional TLS
// and Bearer token credentials.
func NewClientWithOptions(ctx context.Context, addr string, opts Options) (*Client, error) {
	creds, err := transportCredentials(opts)
	if err != nil {
		return nil, err
	}
	dialOpts := []grpc.DialOption{
		grpc.WithTransportCredentials(creds),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(jsonCodec{})),
	}
	if token := strings.TrimSpace(opts.AuthToken); token != "" {
		dialOpts = append(dialOpts, grpc.WithUnaryInterceptor(authUnaryClientInterceptor(token)))
	}
	conn, err := grpc.NewClient(addr, dialOpts...)
	if err != nil {
		return nil, fmt.Errorf("remote: dial %s: %w", addr, err)
	}
	return &Client{conn: conn}, nil
}

func transportCredentials(opts Options) (credentials.TransportCredentials, error) {
	if !opts.UseTLS && strings.TrimSpace(opts.CACertFile) == "" {
		return insecure.NewCredentials(), nil
	}
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile := strings.TrimSpace(opts.CACertFile); caFile != "" {
		pemBytes, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("remote: read CA cert %s: %w", caFile, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("remote: invalid CA cert PEM %s", caFile)
		}
		tlsCfg.RootCAs = pool
	}
	return credentials.NewTLS(tlsCfg), nil
}

func authUnaryClientInterceptor(token string) grpc.UnaryClientInterceptor {
	header := "Bearer " + token
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		ctx = metadata.AppendToOutgoingContext(ctx, "authorization", header)
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// Close closes the gRPC connection.
func (c *Client) Close() error {
	return c.conn.Close()
}

// Graph returns a remote GraphStore.
func (c *Client) Graph() *GraphStore {
	return &GraphStore{conn: c.conn}
}

// Vectors returns a remote VectorIndex.
func (c *Client) Vectors() *VectorIndex {
	return &VectorIndex{conn: c.conn}
}

// KV returns a remote KVStore.
func (c *Client) KV() *KVStore {
	return &KVStore{conn: c.conn}
}

// EventLog returns a remote EventLog.
func (c *Client) EventLog() *EventLogStore {
	return &EventLogStore{conn: c.conn}
}

// invoke calls a gRPC method with JSON encoding.
func invoke(ctx context.Context, conn *grpc.ClientConn, method string, req, resp interface{}) error {
	fullMethod := "/" + serviceName + "/" + method
	return conn.Invoke(ctx, fullMethod, req, resp)
}

// jsonCodec is the client-side JSON codec matching the server's GRPCCodec.
type jsonCodec struct{}

func (jsonCodec) Name() string                         { return "json" }
func (jsonCodec) Marshal(v interface{}) ([]byte, error) { return json.Marshal(v) }
func (jsonCodec) Unmarshal(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}
