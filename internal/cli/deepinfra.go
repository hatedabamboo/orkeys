package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/hatedabamboo/orkeys/internal/deepinfra"
	"github.com/hatedabamboo/orkeys/internal/provider"
	"github.com/hatedabamboo/orkeys/internal/values"
)

const (
	EnvDIKey  = "DEEPINFRA_API_KEY"
	EnvDIBase = "DEEPINFRA_API_BASE"
)

type diToken struct {
	deepinfra.Token
	Limit *float64 `json:"limit"`
	Spend *float64 `json:"spend"`
}

func (a *app) deepinfraCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "deepinfra",
		Aliases: []string{"di"},
		Short:   "Manage DeepInfra API tokens",
		Long: `List, create, change the scopes of and delete DeepInfra API tokens.

DeepInfra sets limits and disables or enables tokens only with a dashboard login. No API key can do it.

Environment:
  ` + EnvDIKey + `    API token (required). list and get need billing:read and account_api_key:read; create,
                       update and delete need account_api_key
  ` + EnvDIBase + `   API base URL (default ` + deepinfra.DefaultBaseURL + `)

Commands that take <token> accept a token ID or an exact token name.`,
		Args: cobra.NoArgs,
	}
	cmd.PersistentFlags().StringVar(&a.diBaseURL, "base-url", envOr(EnvDIBase, deepinfra.DefaultBaseURL), "API base URL (env "+EnvDIBase+")")
	cmd.AddCommand(a.diListCmd(), a.diGetCmd(), a.diCreateCmd(), a.diUpdateCmd(), a.diDeleteCmd(), a.diScopesCmd())
	return cmd
}

func (a *app) diClient() (*deepinfra.Client, error) {
	tok := strings.TrimSpace(os.Getenv(EnvDIKey))
	if tok == "" {
		return nil, fmt.Errorf("%s is not set", EnvDIKey)
	}
	return deepinfra.New(a.diBaseURL, tok, a.timeout), nil
}

func diList(ctx context.Context, c *deepinfra.Client) ([]diToken, error) {
	limits, err := c.KeyLimits(ctx)
	if err != nil {
		return nil, fmt.Errorf("key limits: %w", err)
	}
	tokens, err := c.ListTokens(ctx)
	if deepinfra.IsForbidden(err) {
		fmt.Fprintln(os.Stderr, "warning: this key cannot list tokens; showing key limits only (no scopes, no creation time)")
		tokens = deepinfra.TokensFromLimits(limits)
	} else if err != nil {
		return nil, err
	}
	byID := map[string]deepinfra.KeyLimit{}
	for _, l := range limits {
		byID[l.TokenID] = l
	}
	out := make([]diToken, 0, len(tokens))
	for _, t := range tokens {
		l := byID[t.TokenID]
		out = append(out, diToken{Token: t, Limit: l.Limit, Spend: l.Spend})
	}
	return out, nil
}

func diResolve(tokens []diToken, ref string) (*diToken, error) {
	var byName []*diToken
	for i := range tokens {
		if tokens[i].TokenID == ref {
			return &tokens[i], nil
		}
		if tokens[i].Name == ref {
			byName = append(byName, &tokens[i])
		}
	}
	switch len(byName) {
	case 0:
		return nil, fmt.Errorf("no token matches %q", ref)
	case 1:
		return byName[0], nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%q matches %d tokens, use the token ID:", ref, len(byName))
	for _, t := range byName {
		fmt.Fprintf(&b, "\n  %s  %s", t.TokenID, t.Name)
	}
	return nil, errors.New(b.String())
}

func (a *app) writeDITokens(w io.Writer, tokens []diToken) error {
	if a.output == "json" {
		if tokens == nil {
			tokens = []diToken{}
		}
		return printJSON(w, tokens)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if a.output == "wide" {
		fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tLIMIT\tSPEND\tSCOPES\tPREFIX\tCREATED")
	} else {
		fmt.Fprintln(tw, "ID\tNAME\tSTATUS\tLIMIT\tSPEND\tCREATED")
	}
	for _, t := range tokens {
		status := t.status()
		created := "-"
		if t.CreatedAt > 0 {
			created = t.Created().Format("2006-01-02 15:04")
		}
		if a.output == "wide" {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.TokenID, t.Name, status, values.USDPtr(t.Limit),
				values.USDPtr(t.Spend), strings.Join(t.Scopes, ","), t.Prefix+"..."+t.Fragment, created)
		} else {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", t.TokenID, t.Name, status, values.USDPtr(t.Limit), values.USDPtr(t.Spend), created)
		}
	}
	return tw.Flush()
}

func (t diToken) status() string {
	switch {
	case t.Disabled:
		return "disabled"
	case t.Limit != nil && *t.Limit == 0:
		return "blocked"
	}
	return "active"
}

func (a *app) writeDIToken(w io.Writer, t diToken) error {
	if a.output == "json" {
		return printJSON(w, t)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	rows := [][2]string{
		{"ID", t.TokenID},
		{"Name", t.Name},
		{"Status", t.status()},
		{"Limit (monthly)", values.USDPtr(t.Limit)},
		{"Spend (this month)", values.USDPtr(t.Spend)},
		{"Scopes", strings.Join(t.Scopes, ", ")},
		{"Allowed IPs", strings.Join(t.AllowedIPs, ", ")},
		{"Display", t.Prefix + "..." + t.Fragment},
		{"Created", t.Created().Format("2006-01-02 15:04")},
	}
	for _, e := range t.StatusEvents {
		v := fmt.Sprintf("%s %s by %s", time.Unix(e.At, 0).UTC().Format("2006-01-02 15:04"), e.Action, e.By)
		if e.Reason != "" {
			v += ": " + e.Reason
		}
		rows = append(rows, [2]string{"Status change", v})
	}
	for _, row := range rows {
		fmt.Fprintf(tw, "%s:\t%s\n", row[0], row[1])
	}
	return tw.Flush()
}

func (a *app) diListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List tokens with limit and spend",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.diClient()
			if err != nil {
				return err
			}
			tokens, err := diList(cmd.Context(), c)
			if err != nil {
				return err
			}
			return a.writeDITokens(os.Stdout, tokens)
		},
	}
}

func (a *app) diGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <token>",
		Short: "Show one token",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.diClient()
			if err != nil {
				return err
			}
			tokens, err := diList(cmd.Context(), c)
			if err != nil {
				return err
			}
			t, err := diResolve(tokens, args[0])
			if err != nil {
				return err
			}
			return a.writeDIToken(os.Stdout, *t)
		},
	}
}

func (a *app) diCreateCmd() *cobra.Command {
	var (
		name   string
		scopes []string
		quiet  bool
	)
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a token without a limit (the secret is shown only once)",
		Example: `  orkeys di create --name ci
  KEY=$(orkeys di create --name tmp --scopes inference,models:read -q)`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(name) == "" {
				return errors.New("--name is required")
			}
			if err := diScopes(scopes); err != nil {
				return err
			}
			c, err := a.diClient()
			if err != nil {
				return err
			}
			t, err := c.CreateToken(cmd.Context(), name, scopes)
			if err != nil {
				return err
			}
			switch {
			case quiet:
				fmt.Println(t.Secret)
			case a.output == "json":
				return printJSON(os.Stdout, map[string]any{"token": diToken{Token: t.Token}, "key": t.Secret})
			default:
				if err := a.writeDIToken(os.Stdout, diToken{Token: t.Token}); err != nil {
					return err
				}
				fmt.Printf("\nKey: %s\n", t.Secret)
				fmt.Fprintln(os.Stderr, "NOTE: save this key now. DeepInfra does not show it again. Set a limit in the DeepInfra dashboard.")
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVarP(&name, "name", "n", "", "token name (required)")
	f.StringSliceVar(&scopes, "scopes", []string{"inference"}, "scopes (see `orkeys di scopes`)")
	f.BoolVarP(&quiet, "quiet", "q", false, "print only the secret key")
	return cmd
}

func (a *app) diUpdateCmd() *cobra.Command {
	var scopes []string
	cmd := &cobra.Command{
		Use:     "update <token>",
		Short:   "Replace the scopes of a token",
		Example: `  orkeys di update ci --scopes inference,models:read`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("scopes") {
				return errors.New("nothing to change: pass --scopes")
			}
			if err := diScopes(scopes); err != nil {
				return err
			}
			c, err := a.diClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			tokens, err := diList(ctx, c)
			if err != nil {
				return err
			}
			t, err := diResolve(tokens, args[0])
			if err != nil {
				return err
			}
			nt, err := c.UpdateScopes(ctx, t.TokenID, scopes)
			if err != nil {
				return err
			}
			t.Token = *nt
			return a.writeDIToken(os.Stdout, *t)
		},
	}
	cmd.Flags().StringSliceVar(&scopes, "scopes", nil, "replace the scopes (see `orkeys di scopes`)")
	return cmd
}

// diScopes checks scopes with the same rules as inventory mode.
func diScopes(scopes []string) error {
	if len(scopes) == 0 {
		return errors.New("--scopes: at least one scope is required")
	}
	info, _ := provider.Lookup("deepinfra")
	if err := info.CheckScopes(scopes); err != nil {
		return fmt.Errorf("--scopes: %w", err)
	}
	return nil
}

func (a *app) diDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:     "delete <token>...",
		Aliases: []string{"rm"},
		Short:   "Delete one or more tokens",
		Args:    cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.diClient()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			tokens, err := diList(ctx, c)
			if err != nil {
				return err
			}
			var targets []*diToken
			for _, ref := range args {
				t, err := diResolve(tokens, ref)
				if err != nil {
					return fmt.Errorf("%s: %w", ref, err)
				}
				targets = append(targets, t)
			}
			if !yes {
				if !isTTY() {
					return errors.New("refusing to delete without confirmation: pass --yes")
				}
				fmt.Println("Tokens to delete:")
				for _, t := range targets {
					fmt.Printf("  %s  %s\n", t.TokenID, t.Name)
				}
				if !confirm(fmt.Sprintf("Delete %d token(s)?", len(targets))) {
					return errors.New("aborted")
				}
			}
			var failed int
			for _, t := range targets {
				if err := c.DeleteToken(ctx, t.TokenID); err != nil {
					failed++
					fmt.Fprintf(os.Stderr, "orkeys: %s: %v\n", t.Name, err)
					continue
				}
				fmt.Printf("deleted %s (%s)\n", t.Name, t.TokenID)
			}
			if failed > 0 {
				return fmt.Errorf("%d of %d failed", failed, len(targets))
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}

func (a *app) diScopesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "scopes",
		Short: "List the scopes a token can have",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.diClient()
			if err != nil {
				return err
			}
			scopes, err := c.Scopes(cmd.Context())
			if deepinfra.IsForbidden(err) {
				fmt.Fprintln(os.Stderr, "note: DeepInfra does not list scopes to API keys; showing the scopes of the API schema")
				scopes = deepinfra.KnownScopes
			} else if err != nil {
				return err
			}
			if a.output == "json" {
				return printJSON(os.Stdout, scopes)
			}
			for _, s := range scopes {
				var notes []string
				if s.IsDefault {
					notes = append(notes, "default in the dashboard")
				}
				if s.IsSensitive {
					notes = append(notes, "sensitive: no API key can grant it")
				}
				if len(notes) > 0 {
					fmt.Printf("%s (%s)\n", s.Name, strings.Join(notes, "; "))
				} else {
					fmt.Println(s.Name)
				}
			}
			return nil
		},
	}
}
