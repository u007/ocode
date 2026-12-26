package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"os"

	"github.com/u007/ocode/internal/acp"
	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/bundled"
	"github.com/u007/ocode/internal/mcpcli"
	"github.com/u007/ocode/internal/models"
	"github.com/u007/ocode/internal/remotecli"
	// Registers the OpenAI/Codex provider plugin via its init(). Without this
	// blank import the plugin is never registered, so providerplugin.Get("openai")
	// returns ok=false and ChatGPT OAuth tokens are misrouted to
	// api.openai.com/v1/chat/completions (401 missing_scope) instead of the
	// Codex backend.
	"github.com/u007/ocode/internal/cli"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/debugcli"
	"github.com/u007/ocode/internal/lsp"
	"github.com/u007/ocode/internal/messaging"
	"github.com/u007/ocode/internal/paths"
	_ "github.com/u007/ocode/internal/plugin/codex"
	_ "github.com/u007/ocode/internal/plugin/grok"
	"github.com/u007/ocode/internal/reminders"
	"github.com/u007/ocode/internal/runcli"
	"github.com/u007/ocode/internal/scheduler"
	"github.com/u007/ocode/internal/secretcli"
	"github.com/u007/ocode/internal/server"
	"github.com/u007/ocode/internal/sessioncli"
	"github.com/u007/ocode/internal/shell/sandbox"
	"github.com/u007/ocode/internal/skill"
	"github.com/u007/ocode/internal/tui"
	"github.com/u007/ocode/internal/version"
	"github.com/u007/ocode/web"
)

//go:embed all:skills
var bundledSkills embed.FS

//go:embed all:.opencode/plugins
var bundledPlugins embed.FS

//go:embed deepseek-v4-flash.OCODE.md muse-spark-1.2.OCODE.md minimax-m3.OCODE.md
var bundledModelConfigs embed.FS

// bundledSkillsFS exposes the embedded skills/ tree to the skill package
// as a plain fs.FS rooted at the repo root (the natural embed shape).
// The installer descends into "skills/" itself; this keeps the embed
// path explicit in main.go and matches the way the real binary
// discovers its skills.
func bundledSkillsFS() fs.FS {
	return bundledSkills
}

// bundledModelConfigFS exposes the embedded model-specific OCODE.md files
// (the concrete, non-wildcard *.OCODE.md at the repo root, e.g.
// deepseek-v4-flash.OCODE.md, muse-spark-1.2.OCODE.md and minimax-m3.OCODE.md)
// as a plain fs.FS. The agent package uses these as a fallback when no
// disk-based model context file is found, ensuring every build ships with
// its own model instructions baked in. NOTE: a wildcard-named file (a stem
// ending in '*') is intentionally absent — go:embed cannot embed filenames
// containing '*', and the wildcard form only matters for disk-based wildcard
// matching (handled by LoadModelContext against the working tree), not the
// exact-name bundled fallback. Add any new concrete model prompt file here
// so it is baked into the build.
func bundledModelConfigFS() fs.FS {
	return bundledModelConfigs
}

// registerBundled wires the embedded skills and plugins file systems into the
// runtime loaders and materializes them to disk as the lowest-precedence
// fallback. This lets a bare binary serve its bundled skills/agents even when
// no disk copy exists, while any disk copy still overrides the embedded one.
func registerBundled() {
	if fsys := bundledSkillsFS(); fsys != nil {
		skill.SetBundledFS(fsys)
		bundled.SetEmbeddedSkills(fsys)
	}
	bundled.SetEmbeddedPlugins(bundledPlugins)
	if err := bundled.EnsureExtracted(); err != nil {
		log.Printf("ocode: bundled asset extraction failed: %v", err)
	}
}

// schedulerSetup returns the server setup hook that starts a scheduler.Service
// for the current working directory and attaches it to the server. Errors
// starting the scheduler are logged but non-fatal: the HTTP API must still
// come up even if the scheduler is unavailable (e.g. config not ready).
func schedulerSetup() func(*server.Server) error {
	return func(srv *server.Server) error {
		wd, err := os.Getwd()
		if err != nil {
			wd = "."
		}
		cfg, err := config.Load()
		if err != nil {
			log.Printf("serve: scheduler disabled (config load: %v)", err)
			return nil
		}
		runner := &serverSchedulerRunner{cfg: cfg, projectRoot: wd}
		svc, err := scheduler.StartForHost(cfg, wd, runner)
		if err != nil {
			log.Printf("serve: scheduler disabled (start: %v)", err)
			return nil
		}
		srv.SetScheduler(svc)
		store, _ := scheduler.DefaultStorePath(wd)
		log.Printf("serve: scheduler attached (store: %s)", store)

		// Reminders and the task list share the cron service's outbox and run
		// history, so one drainer fans out both kinds of result to Telegram /
		// the RC bridge / the web Outbox panel. Non-fatal for the same reason
		// the scheduler is: a broken reminder list must not stop the HTTP API.
		if err := srv.AttachReminders(wd, cfg, nil); err != nil {
			log.Printf("serve: reminders disabled (start: %v)", err)
			return nil
		}
		rstore, _ := reminders.DefaultStorePath(wd)
		log.Printf("serve: reminders attached (store: %s)", rstore)

		// Cron is per PROJECT, so arm every saved local project now rather than
		// waiting for someone to open its Cron tab. Without this a reminder in a
		// project nobody has looked at would silently never fire, and would never
		// reach the Telegram drainer either.
		srv.WarmCronProjects()
		return nil
	}
}

// serverSchedulerRunner adapts server.schedulerRunner's role here so the
// scheduler package's import graph stays clean (server imports scheduler, not
// the other way around). The concrete RunScheduledJob lives in
// internal/server/scheduler_runner.go; this thin shim lets main.go build a
// host-injected runner without importing that file's internals.
type serverSchedulerRunner struct {
	cfg         *config.Config
	projectRoot string
}

func (r *serverSchedulerRunner) RunScheduledJob(ctx context.Context, j *scheduler.Job) (string, error) {
	// Delegate to the server-package concrete runner so all the agent / tool /
	// session / cfg plumbing stays in one place.
	return server.RunScheduledJob(ctx, r.cfg, r.projectRoot, j)
}

func main() {
	// Make user-installed CLIs resolvable for every shell and subprocess ocode
	// spawns: ~/.local/bin and ~/bin are added by interactive shell rc files
	// (~/.zshrc), which a login shell (`<shell> -l -c`) does NOT source — so a
	// service/cron/minimal-env launch would otherwise fail with
	// `zsh:1: command not found: claude`. See config.EnsureUserBinPath.
	config.EnsureUserBinPath()

	// Check for help flag at top level before any subcommand
	if len(os.Args) > 1 && (os.Args[1] == "-h" || os.Args[1] == "--help") {
		printUsage()
		return
	}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "sandbox-confine":
			// Hidden re-exec entry for the Linux Landlock backend (see
			// internal/shell/sandbox). The confiner applies the ruleset to
			// itself and execs bash; on success this process is replaced.
			os.Exit(sandbox.ConfineEntrypoint(os.Args))
		case "version", "--version", "-version":
			fmt.Println(version.Version)
			return
		case "mcp":
			if err := mcpcli.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "run":
			// Headless runs load the same prompt as the TUI: without the
			// embedded skills FS, bundled and Kaizen skills (and their
			// force-injected digests) are silently absent.
			registerBundled()
			if fsys := bundledModelConfigFS(); fsys != nil {
				agent.SetBundledModelConfigFS(fsys)
			}
			if err := runcli.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "serve":
			// Register the embedded skills FS so that /api/skills and the
			// discovery system can find bundled skills.
			registerBundled()
			if fsys := bundledModelConfigFS(); fsys != nil {
				agent.SetBundledModelConfigFS(fsys)
			}
			if err := server.Run(os.Args[2:], web.FS(), schedulerSetup()); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "web":
			// Register the embedded skills FS so that /api/skills and the
			// discovery system can find bundled skills.
			registerBundled()
			if fsys := bundledModelConfigFS(); fsys != nil {
				agent.SetBundledModelConfigFS(fsys)
			}
			args := append([]string{"--open"}, os.Args[2:]...)
			if err := server.Run(args, web.FS(), schedulerSetup()); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "acp":
			if err := acp.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "session":
			if err := sessioncli.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "orchestrate":
			if err := cli.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "debug":
			if err := debugcli.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "remote":
			if err := remotecli.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "remote-receive-config":
			// Hidden subcommand: piped a framed credential/config payload on
			// stdin by the connecting client's sync stage (internal/remote),
			// never invoked directly by a user. Deliberately absent from
			// printUsage, same as lsp-daemon above.
			if err := remotecli.RunReceiveConfig(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "models":
			if err := models.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "lsp-daemon":
			// Hidden subcommand: spawned detached by Manager.ClientForExt's
			// shared-broker discovery path (internal/lsp/manager.go), never
			// invoked directly by a user. Deliberately absent from
			// printUsage.
			if err := lsp.RunDaemon(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "secret":
			if err := secretcli.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "skills":
			// Register the embedded skills tree before delegating.
			// Safe to call here: no goroutines have started yet.
			registerBundled()
			if fsys := bundledModelConfigFS(); fsys != nil {
				agent.SetBundledModelConfigFS(fsys)
			}
			if err := skill.Run(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}

	agent.PreloadRegistry()

	// Register the embedded skills FS once so both the TUI and the
	// skill package can discover bundled skills at runtime.
	registerBundled()

	// Register the embedded model-specific OCODE.md files so they are
	// available as a fallback when no disk-based model context file is
	// found. This ensures every build ships with its own model instructions.
	if fsys := bundledModelConfigFS(); fsys != nil {
		agent.SetBundledModelConfigFS(fsys)
	}

	opts := tui.RunOptions{WebFS: web.FS()}
	for i := 1; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "-session":
			if i+1 < len(os.Args) {
				opts.SessionID = os.Args[i+1]
				i++
			}
		case "-continue":
			opts.Continue = true
		case "-yolo", "--yolo", "--dangerously-skip-permissions":
			// --dangerously-skip-permissions is the OpenCode-compatible alias
			// for YOLO mode: auto-approve every permission request without
			// prompting the user.
			opts.YOLO = true
		case "-permission-mode", "--permission-mode":
			if i+1 < len(os.Args) {
				mode := os.Args[i+1]
				if mode != "auto" && mode != "off" {
					fmt.Fprintf(os.Stderr, "ocode: invalid --permission-mode %q (want auto or off)\n", mode)
					os.Exit(2)
				}
				opts.PermissionMode = mode
				i++
			}
		case "-effort", "--effort":
			if i+1 < len(os.Args) {
				level := os.Args[i+1]
				if _, ok := config.ThinkingBudgetForLabel(level); !ok {
					fmt.Fprintf(os.Stderr, "ocode: invalid --effort %q (want off, low, med, high, xhigh, or max)\n", level)
					os.Exit(2)
				}
				opts.Effort = level
				i++
			}
		}
	}

	if gd, err := paths.GlobalDataDir(); err == nil {
		if st, err := messaging.NewStore(gd + "/messaging.sqlite"); err == nil {
			mgr := messaging.NewManager(st, gd)
			messaging.DefaultManager = mgr
			go func() {
				accs, _ := st.ListAccounts()
				for _, a := range accs {
					_ = mgr.StartAccount(context.Background(), a)
				}
			}()
		}
	}

	if err := tui.Run(opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println("ocode - AI coding agent")
	fmt.Println()
	fmt.Println("Usage: ocode [global options] <command> [command options]")
	fmt.Println()
	fmt.Println("Global Options:")
	fmt.Println("  -h, --help       Show this help message")
	fmt.Println("  --version        Show version information")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  run              Run a prompt non-interactively (headless)")
	fmt.Println("  serve            Start the HTTP server with web UI")
	fmt.Println("  web              Start server and open browser (alias for 'serve --open')")
	fmt.Println("  acp              Run Agent Client Protocol (ACP) server (Zed integration)")
	fmt.Println("  mcp              Manage MCP (Model Context Protocol) servers")
	fmt.Println("  models           List available models")
	fmt.Println("  skills           Manage skills")
	fmt.Println("  secret           Encrypt/decrypt project files or dirs (init, encrypt, decrypt, rekey)")
	fmt.Println("  debug            Print project-scoping info (slug, data/sessions dirs)")
	fmt.Println("  remote           Connect to (and provision) ocode on a remote SSH host")
	fmt.Println("  version          Show version information")
	fmt.Println()
	fmt.Println("TUI Mode (no command):")
	fmt.Println("  ocode [options]  Start the interactive TUI")
	fmt.Println()
	fmt.Println("TUI Options:")
	fmt.Println("  -session <id>    Resume a specific session by ID")
	fmt.Println("  -continue        Continue the most recent session")
	fmt.Println("  -yolo, --yolo, --dangerously-skip-permissions")
	fmt.Println("                   Auto-approve all permission prompts")
	fmt.Println("  --permission-mode <auto|off>")
	fmt.Println("                   Set permission mode (default: auto)")
	fmt.Println("  -effort <off|low|med|high|xhigh|max>")
	fmt.Println("                   Set reasoning effort (thinking budget) level")
	fmt.Println()
	fmt.Println("Run 'ocode <command> -h' for command-specific help.")
}
