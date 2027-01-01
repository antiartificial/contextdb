package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/antiartificial/contextdb/internal/dsl"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/pkg/client"
)

func runShell(args []string) {
	fs := flag.NewFlagSet("contextdb shell", flag.ExitOnError)
	dataDir := fs.String("data-dir", os.Getenv("CONTEXTDB_DATA_DIR"), "BadgerDB data directory (empty uses ephemeral memory store)")
	ns := fs.String("namespace", getenv("CONTEXTDB_NAMESPACE", "default"), "initial namespace")
	mode := fs.String("mode", getenv("CONTEXTDB_NAMESPACE_MODE", "belief_system"), "namespace mode (general, belief_system, agent_memory, procedural)")
	_ = fs.Parse(args)

	db, err := client.Open(client.Options{
		Mode:    client.ModeEmbedded,
		DataDir: *dataDir,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb shell: open failed: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := runShellSession(context.Background(), db, *ns, parseNamespaceMode(*mode), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "contextdb shell: %v\n", err)
		os.Exit(1)
	}
}

func parseNamespaceMode(raw string) namespace.Mode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "belief_system":
		return namespace.ModeBeliefSystem
	case "agent_memory":
		return namespace.ModeAgentMemory
	case "procedural":
		return namespace.ModeProcedural
	default:
		return namespace.ModeGeneral
	}
}

func runShellSession(ctx context.Context, db *client.DB, activeNS string, mode namespace.Mode, in io.Reader, out io.Writer) error {
	if strings.TrimSpace(activeNS) == "" {
		activeNS = "default"
	}
	fmt.Fprintf(out, "contextdb shell (namespace=%s, mode=%s). Type 'help' for commands, 'exit' to quit.\n", activeNS, mode)
	scanner := bufio.NewScanner(in)
	for {
		fmt.Fprintf(out, "contextdb[%s]> ", activeNS)
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		cmd, rest, _ := strings.Cut(line, " ")
		cmd = strings.ToLower(strings.TrimSpace(cmd))
		rest = strings.TrimSpace(rest)

		switch cmd {
		case "exit", "quit", "\\q":
			fmt.Fprintln(out, "bye")
			return nil
		case "help", "?":
			fmt.Fprintln(out, "Commands:")
			fmt.Fprintln(out, "  use <namespace>             Switch active namespace")
			fmt.Fprintln(out, "  write <source> | <content>  Write a claim to the active namespace")
			fmt.Fprintln(out, "  query <Pipe or CQL DSL>     Execute a Pipe or CQL DSL query")
			fmt.Fprintln(out, "  conflicts                   Compute belief diff / conflicts")
			fmt.Fprintln(out, "  policy                      Inspect namespace governance policy")
			fmt.Fprintln(out, "  audit                       Verify SHA-256 tamper-evident audit hash chain")
			fmt.Fprintln(out, "  exit                        Quit shell")
		case "use":
			if rest == "" {
				fmt.Fprintln(out, "usage: use <namespace>")
				continue
			}
			activeNS = rest
			fmt.Fprintf(out, "active namespace set to %s\n", activeNS)
		case "write":
			src, content, ok := strings.Cut(rest, "|")
			if !ok || strings.TrimSpace(content) == "" {
				fmt.Fprintln(out, "usage: write <source_id> | <content>")
				continue
			}
			res, err := db.Namespace(activeNS, mode).Write(ctx, client.WriteRequest{
				SourceID: strings.TrimSpace(src),
				Content:  strings.TrimSpace(content),
			})
			if err != nil {
				fmt.Fprintf(out, "error: %v\n", err)
				continue
			}
			fmt.Fprintf(out, "admitted=%v node_id=%s conflicts=%d\n", res.Admitted, res.NodeID, len(res.ConflictIDs))
		case "query":
			if rest == "" {
				fmt.Fprintln(out, "usage: query <Pipe or CQL DSL>")
				continue
			}
			parsed, err := dsl.Parse(rest)
			if err != nil {
				fmt.Fprintf(out, "parse error: %v\n", err)
				continue
			}
			results, err := db.Namespace(activeNS, mode).Retrieve(ctx, dsl.ToRetrieveRequest(parsed))
			if err != nil {
				fmt.Fprintf(out, "query error: %v\n", err)
				continue
			}
			filtered := dsl.FilterClientResults(results, parsed)
			raw, _ := json.MarshalIndent(filtered, "", "  ")
			fmt.Fprintln(out, string(raw))
		case "conflicts":
			graph, _, _, _ := db.Stores()
			diff, err := retrieval.ComputeBeliefDiff(ctx, graph, activeNS, nil)
			if err != nil {
				fmt.Fprintf(out, "error: %v\n", err)
				continue
			}
			raw, _ := json.MarshalIndent(diff, "", "  ")
			fmt.Fprintln(out, string(raw))
		case "policy":
			pol, err := db.Namespace(activeNS, mode).GovernancePolicy(ctx)
			if err != nil {
				fmt.Fprintf(out, "error: %v\n", err)
				continue
			}
			raw, _ := json.MarshalIndent(pol, "", "  ")
			fmt.Fprintln(out, string(raw))
		case "audit":
			rep, err := db.Namespace(activeNS, mode).VerifyAuditChain(ctx)
			if err != nil {
				fmt.Fprintf(out, "error: %v\n", err)
				continue
			}
			raw, _ := json.MarshalIndent(rep, "", "  ")
			fmt.Fprintln(out, string(raw))
		default:
			fmt.Fprintf(out, "unknown command %q (type 'help')\n", cmd)
		}
	}
	return scanner.Err()
}
