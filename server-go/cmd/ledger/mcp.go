package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"local/ledger/internal/ledger"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type bearerTransport struct {
	token string
	base  http.RoundTripper
}

func (t bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(copy)
}

func runMCP(args []string) error {
	flags := flag.NewFlagSet("mcp-stdio", flag.ContinueOnError)
	endpoint := flags.String("url", "http://127.0.0.1:18770/mcp", "RICHME Streamable HTTP MCP endpoint")
	path := flags.String("key-file", "", "private file containing the MCP API key")
	legacyPath := flags.String("token-file", "", "legacy alias for --key-file")
	if e := flags.Parse(args); e != nil {
		return e
	}
	u, e := url.Parse(*endpoint)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid MCP endpoint")
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return errors.New("remote MCP connections require HTTPS")
	}
	if *path != "" && *legacyPath != "" && *path != *legacyPath {
		return errors.New("--key-file and --token-file must identify the same file")
	}
	keyPath := *path
	if keyPath == "" {
		keyPath = *legacyPath
	}
	if keyPath == "" {
		keyPath = os.Getenv("RICHME_MCP_API_KEY_FILE")
	}
	if keyPath == "" {
		keyPath = os.Getenv("RICHME_MCP_TOKEN_FILE")
	}
	secret := strings.TrimSpace(os.Getenv("RICHME_MCP_API_KEY"))
	if keyPath != "" {
		info, e := os.Stat(keyPath)
		if e != nil {
			return errors.New("MCP API key file cannot be read")
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return errors.New("MCP API key file must be a private regular file (chmod 600)")
		}
		raw, e := os.ReadFile(keyPath)
		if e != nil {
			return errors.New("MCP API key file cannot be read")
		}
		secret = strings.TrimSpace(string(raw))
	}
	if secret == "" {
		return errors.New("--key-file, RICHME_MCP_API_KEY_FILE or RICHME_MCP_API_KEY is required")
	}
	if !strings.HasPrefix(secret, "richme_") || strings.ContainsAny(secret, "\r\n") {
		return errors.New("invalid RICHME MCP API key")
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "richme-stdio", Version: version}, nil)
	httpClient := &http.Client{Transport: bearerTransport{secret, http.DefaultTransport}, Timeout: 110 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	ctx := context.Background()
	session, e := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: u.String(), HTTPClient: httpClient}, nil)
	if e != nil {
		return fmt.Errorf("RICHME MCP connection failed: %w", e)
	}
	defer session.Close()
	server := mcp.NewServer(&mcp.Implementation{Name: "RICHME", Version: version}, &mcp.ServerOptions{Instructions: session.InitializeResult().Instructions})
	for tool, e := range session.Tools(ctx, nil) {
		if e != nil {
			return e
		}
		name := tool.Name
		server.AddTool(tool, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: r.Params.Arguments})
		})
	}
	return server.Run(ctx, &mcp.StdioTransport{})
}

func runMCPKey(args []string, legacy bool) error {
	flags := flag.NewFlagSet("mcp-key", flag.ContinueOnError)
	data := flags.String("data-dir", "./data", "server data directory")
	user := flags.String("user", "", "existing username")
	name := flags.String("name", "Local MCP", "connection name")
	scope := flags.String("scope", "read", "read or read_write")
	days := flags.Int("days", 365, "validity: 1–365 days")
	output := flags.String("key-file", "", "new private API key file (never overwritten)")
	legacyOutput := flags.String("token-file", "", "legacy alias for --key-file")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if *output != "" && *legacyOutput != "" && *output != *legacyOutput {
		return errors.New("--key-file and --token-file must identify the same file")
	}
	if *output == "" {
		*output = *legacyOutput
	}
	if *user == "" || *output == "" {
		return errors.New("--user and --key-file are required")
	}
	dbPath := filepath.Join(*data, "ledger.sqlite3")
	if _, e := os.Stat(dbPath); e != nil {
		return errors.New("existing RICHME database not found")
	}
	file, e := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	ok := false
	defer func() {
		file.Close()
		if !ok {
			os.Remove(*output)
		}
	}()
	s, e := ledger.Open(dbPath, "")
	if e != nil {
		return e
	}
	defer s.Close()
	result, e := s.MintMCPKey(context.Background(), *user, *name, *scope, *days)
	if e != nil {
		return e
	}
	defer func() {
		if !ok {
			_, _ = s.DB.Exec("UPDATE mcp_tokens SET revoked_at=? WHERE id=?", time.Now().UTC().Format(time.RFC3339Nano), result["id"])
		}
	}()
	if _, e = fmt.Fprintln(file, result["api_key"]); e != nil {
		return e
	}
	if e = file.Sync(); e != nil {
		return e
	}
	if e = file.Close(); e != nil {
		return e
	}
	delete(result, "api_key")
	if legacy {
		result["token_file"] = *output
	} else {
		result["key_file"] = *output
	}
	ok = true
	return json.NewEncoder(os.Stdout).Encode(result)
}
