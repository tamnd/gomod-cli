package gomod

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes the Go Module Proxy as a kit Domain.
//
// A multi-domain host (ant) enables it with a single blank import:
//
//	import _ "github.com/tamnd/gomod-cli/gomod"
//
// The same Domain also builds the standalone gomod binary (see cli.NewApp).
func init() { kit.Register(Domain{}) }

// Domain is the gomod driver.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "gomod",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "gomod",
			Short:  "Query the Go Module Proxy.",
			Long: `gomod queries proxy.golang.org for module versions, info, and go.mod files.

No API key required. Output is newline-delimited JSON so it pipes into jq
and the rest of your toolchain.`,
			Site: Host,
			Repo: "https://github.com/tamnd/gomod-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// latest: fetch the latest version of a module.
	kit.Handle(app, kit.OpMeta{Name: "latest", Group: "read", Single: true,
		Summary: "Show the latest version of a module",
		Args:    []kit.Arg{{Name: "module", Help: "module path (e.g. github.com/gin-gonic/gin)"}}}, getLatest)

	// versions: list all versions of a module.
	kit.Handle(app, kit.OpMeta{Name: "versions", Group: "read", List: true,
		Summary: "List all known versions of a module",
		Args:    []kit.Arg{{Name: "module", Help: "module path"}}}, listVersions)

	// info: fetch info for a specific version.
	kit.Handle(app, kit.OpMeta{Name: "info", Group: "read", Single: true,
		Summary: "Show info for a specific version",
		Args: []kit.Arg{
			{Name: "module", Help: "module path"},
			{Name: "version", Help: "version (e.g. v1.9.0)"},
		}}, getInfo)

	// mod: fetch the go.mod for a specific version.
	kit.Handle(app, kit.OpMeta{Name: "mod", Group: "read", Single: true,
		Summary: "Show the go.mod for a specific version",
		Args: []kit.Arg{
			{Name: "module", Help: "module path"},
			{Name: "version", Help: "version (e.g. v1.9.0)"},
		}}, getMod)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// ─── inputs ──────────────────────────────────────────────────────────────────

type moduleRef struct {
	Module string  `kit:"arg" help:"module path"`
	Client *Client `kit:"inject"`
}

type versionRef struct {
	Module  string  `kit:"arg" help:"module path"`
	Version string  `kit:"arg" help:"version"`
	Client  *Client `kit:"inject"`
}

type listRef struct {
	Module string  `kit:"arg" help:"module path"`
	Limit  int     `kit:"flag,inherit" help:"max results"`
	Client *Client `kit:"inject"`
}

// ─── handlers ────────────────────────────────────────────────────────────────

func getLatest(ctx context.Context, in moduleRef, emit func(*ModuleInfo) error) error {
	info, err := in.Client.Latest(ctx, in.Module)
	if err != nil {
		return mapErr(err)
	}
	return emit(info)
}

func listVersions(ctx context.Context, in listRef, emit func(*versionItem) error) error {
	versions, err := in.Client.Versions(ctx, in.Module)
	if err != nil {
		return mapErr(err)
	}
	for i, v := range versions {
		if in.Limit > 0 && i >= in.Limit {
			break
		}
		if err := emit(&versionItem{Module: in.Module, Version: v}); err != nil {
			return err
		}
	}
	return nil
}

// versionItem is the record type emitted by the versions command.
type versionItem struct {
	Module  string `json:"module"`
	Version string `json:"version"`
}

func getInfo(ctx context.Context, in versionRef, emit func(*ModuleInfo) error) error {
	info, err := in.Client.Info(ctx, in.Module, in.Version)
	if err != nil {
		return mapErr(err)
	}
	return emit(info)
}

func getMod(ctx context.Context, in versionRef, emit func(*ModContent) error) error {
	mc, err := in.Client.Mod(ctx, in.Module, in.Version)
	if err != nil {
		return mapErr(err)
	}
	return emit(mc)
}

// ─── Resolver: pure URI string functions ─────────────────────────────────────

// Classify turns a module path or proxy URL into a (type, id) pair.
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if u, err2 := url.Parse(input); err2 == nil &&
		(u.Scheme == "http" || u.Scheme == "https") {
		p := strings.Trim(u.Path, "/")
		return "module", p, nil
	}
	if input == "" {
		return "", "", errs.Usage("empty module reference")
	}
	return "module", strings.Trim(input, "/"), nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	if uriType != "module" {
		return "", errs.Usage("gomod has no resource type %q", uriType)
	}
	return DefaultBaseURL + "/" + strings.Trim(id, "/") + "/@latest", nil
}

// mapErr converts library errors into kit error kinds.
func mapErr(err error) error {
	if errors.Is(err, ErrNotFound) {
		return errs.NotFound("%s", err.Error())
	}
	return err
}
