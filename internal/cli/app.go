// Package cli is the command-line interface.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	libcli "github.com/shhac/lib-agent-cli/cli"
	"github.com/shhac/lib-agent-cli/xdg"
	_ "github.com/shhac/lib-agent-cli/yaml" // --format yaml
	output "github.com/shhac/lib-agent-output"
	"github.com/spf13/cobra"

	"github.com/shhac/agent-aws-config/internal/profile"
	"github.com/shhac/agent-aws-config/internal/settings"
	"github.com/shhac/agent-aws-config/internal/store"
	"github.com/shhac/agent-aws-config/internal/vault"
)

const (
	appName     = "agent-aws-config"
	formatTable = "table"
)

// App is everything a command needs from the outside world.
type App struct {
	Store    store.Store
	Settings settings.File
	Vault    vault.Vault
	Out, Err io.Writer
	Home     string
	Version  string
	// Terminal is whether a person is reading the output.
	Terminal bool

	globals libcli.Globals
}

// New wires the app to the real files.
func New(version string) *App {
	home, _ := os.UserHomeDir()
	return &App{
		Store: store.Store{
			ConfigPath:      awsPath("AWS_CONFIG_FILE", home, "config"),
			CredentialsPath: awsPath("AWS_SHARED_CREDENTIALS_FILE", home, "credentials"),
			StateDir:        xdg.StateDir(appName),
			Now:             time.Now,
		},
		Settings: settings.File{Dir: xdg.ConfigDir(appName)},
		Vault:    vault.New(),
		Out:      os.Stdout,
		Err:      os.Stderr,
		Home:     home,
		Version:  version,
		Terminal: isTerminal(os.Stdout),
	}
}

func awsPath(variable, home, name string) string {
	path := os.Getenv(variable)
	if path == "" {
		return filepath.Join(home, ".aws", name)
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(home, rest)
	}
	return path
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// errFindings makes the exit code 1 when the report itself said why.
var errFindings = errors.New("problems found")

// Run executes one command line and returns the exit code.
func (a *App) Run(args []string) int {
	root := a.root()
	root.SetArgs(args)
	root.SetOut(a.Out)
	root.SetErr(a.Err)
	err := root.Execute()
	if err == nil {
		return 0
	}
	if !errors.Is(err, errFindings) {
		a.printError(err)
	}
	return 1
}

func (a *App) printError(err error) {
	if !a.table() {
		output.WriteError(a.Err, err)
		return
	}
	_, _ = fmt.Fprintf(a.Err, "error: %s\n", err)
	var detailed *output.Error
	if output.As(err, &detailed) && detailed.Hint != "" {
		_, _ = fmt.Fprintf(a.Err, "hint: %s\n", detailed.Hint)
	}
}

func (a *App) root() *cobra.Command {
	root := libcli.NewRoot(libcli.Options{
		Use:         appName,
		Short:       "Manage AWS profiles in ~/.aws/config and ~/.aws/credentials",
		Version:     a.Version,
		Globals:     &a.globals,
		UnknownHint: "run '" + appName + " --help'",
	})
	libcli.AllowFormats(root, formatTable)
	flags := root.PersistentFlags()
	flags.Lookup("format").Usage = "Output format: table, json, jsonl or yaml (default: table at a terminal, otherwise jsonl)"
	// Nothing here makes a request or has a debug log.
	_ = flags.MarkHidden("timeout")
	_ = flags.MarkHidden("debug")
	root.AddCommand(
		a.listCommand(), a.showCommand(), a.doctorCommand(), a.gridCommand(),
		a.renameCommand(), a.removeCommand(), a.loginCommand(), a.keysCommand(),
		a.accountsCommand(), a.usageCommand(),
	)
	return root
}

func (a *App) table() bool {
	if a.globals.Format == "" {
		return a.Terminal
	}
	return a.globals.Format == formatTable
}

func (a *App) format() output.Format {
	f, err := output.ResolveFormat(a.globals.Format, output.FormatNDJSON)
	if err != nil {
		return output.FormatNDJSON
	}
	return f
}

func (a *App) printRecords(records []any) error {
	return output.WriteList(a.Out, a.format(), records, nil, nil)
}

func (a *App) printRecord(record any) error {
	return output.Print(a.Out, record, a.format(), nil)
}

// view is what a read-only command works from.
type view struct {
	snapshot store.Snapshot
	set      *profile.Set
	chosen   map[string]string
	accounts []profile.Account
}

func (a *App) load() (view, error) {
	snapshot, err := a.Store.Load()
	if err != nil {
		return view{}, err
	}
	saved, err := a.Settings.Load()
	if err != nil {
		return view{}, err
	}
	set := profile.NewSet(snapshot.Files())
	return view{snapshot: snapshot, set: set, chosen: saved.Accounts, accounts: set.Accounts(saved.Accounts)}, nil
}

func (v view) accountName(id string) string {
	for _, a := range v.accounts {
		if a.ID == id {
			return a.Name
		}
	}
	return id
}

func (a *App) completeProfiles(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	v, err := a.load()
	if err != nil || len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return profile.Names(v.set.All()), cobra.ShellCompDirectiveNoFileComp
}

// tilde shortens a path in the home directory for display.
func (a *App) tilde(path string) string {
	if rest, ok := strings.CutPrefix(path, a.Home+string(filepath.Separator)); ok && a.Home != "" {
		return "~/" + filepath.ToSlash(rest)
	}
	return path
}
