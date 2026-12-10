// Package flags dispatches CLI commands and parses their flags.
package flags

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func Run(ctx context.Context, cmds ...*CmdDef) error {
	return run(ctx, os.Args[1:], cmds)
}

func run(ctx context.Context, args []string, cmds []*CmdDef) error {
	cmd := bestMatch(args, cmds)
	if cmd == nil {
		return unknownCommandErr(args)
	}

	fs := flag.NewFlagSet(strings.Join(cmd.name, " "), flag.ContinueOnError)
	fs.Usage = func() { printUsage(fs, cmd, cmds) }
	for _, p := range cmd.args {
		p.reset()
	}
	for _, p := range cmd.flags {
		p.Register(fs)
	}
	if err := fs.Parse(args[len(cmd.name):]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	values := fs.Args()
	if len(values) > len(cmd.args) {
		return unexpectedArgErr(cmd, values[len(cmd.args):])
	}
	for i, value := range values {
		p := cmd.args[i]
		if err := p.Parse(value); err != nil {
			name, _ := p.usage()
			return fmt.Errorf("invalid argument %s: %w", name, err)
		}
	}
	if cmd.On == nil {
		return fmt.Errorf("no action defined for command %q", fs.Name())
	}
	return cmd.On(ctx)
}

type CmdDef struct {
	name  []string
	help  string
	args  []Arg
	flags []Arg
	On    func(context.Context) error
}

func Cmd(name ...string) *CmdDef {
	return &CmdDef{name: name}
}

// Args binds positionals in declaration order. Omitted arguments keep their defaults.
func (c *CmdDef) Args(params ...Arg) *CmdDef {
	c.args = append(c.args, params...)
	return c
}

func (c *CmdDef) Flags(params ...Arg) *CmdDef {
	c.flags = append(c.flags, params...)
	return c
}

func (c *CmdDef) Help(help string) *CmdDef                      { c.help = help; return c }
func (c *CmdDef) Action(on func(context.Context) error) *CmdDef { c.On = on; return c }

func bestMatch(args []string, cmds []*CmdDef) *CmdDef {
	var best *CmdDef
	for i := range cmds {
		c := cmds[i]
		n := len(c.name)
		if n > len(args) || !slices.Equal(c.name, args[:n]) {
			continue
		}
		if best == nil || n > len(best.name) {
			best = c
		}
	}
	return best
}

func printUsage(fs *flag.FlagSet, cmd *CmdDef, cmds []*CmdDef) {
	prog := filepath.Base(os.Args[0])
	out := fs.Output()
	_, _ = fmt.Fprintln(out, "Usage:")
	for _, c := range cmds {
		if len(cmd.name) == 0 || slices.Equal(c.name, cmd.name) {
			usage := append([]string{prog}, c.name...)
			for _, p := range c.args {
				name, _ := p.usage()
				usage = append(usage, "["+name+"]")
			}
			_, _ = fmt.Fprintf(out, "  %s\t— %s\n", strings.Join(usage, " "), c.help)
		}
	}
	for _, p := range cmd.args {
		name, help := p.usage()
		_, _ = fmt.Fprintf(out, "  %s\t%s\n", name, help)
	}
	_, _ = fmt.Fprintln(out, "  -help\tshow help")
	fs.PrintDefaults()
}

func unknownCommandErr(args []string) error {
	if len(args) == 0 {
		return errors.New("no default command")
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func unexpectedArgErr(cmd *CmdDef, args []string) error {
	if len(cmd.name) == 0 {
		if len(cmd.args) == 0 {
			return unknownCommandErr(args)
		}
		return fmt.Errorf("unexpected argument %q", args[0])
	}
	return fmt.Errorf("%s: unexpected argument %q", strings.Join(cmd.name, " "), args[0])
}
