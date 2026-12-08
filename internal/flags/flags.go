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

	fs := cmd.fs
	fs.Usage = func() { printUsage(cmd, cmds) }
	if err := fs.Parse(args[len(cmd.name):]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return unexpectedArgErr(cmd)
	}
	if cmd.On == nil {
		return fmt.Errorf("no action defined for command %q", fs.Name())
	}
	return cmd.On(ctx)
}

type CmdDef struct {
	name []string
	fs   *flag.FlagSet
	help string
	On   func(context.Context) error
}

type Arg interface {
	setFlag(fs *flag.FlagSet)
}

type Flag struct {
	To   *bool
	Name string
	Def  bool
	Help string
}

var _ Arg = Flag{}

func (f Flag) setFlag(fs *flag.FlagSet) { fs.BoolVar(f.To, f.Name, f.Def, f.Help) }

func Cmd(name ...string) *CmdDef {
	return &CmdDef{
		name: name,
		fs:   flag.NewFlagSet(strings.Join(name, " "), flag.ContinueOnError),
	}
}

func (c *CmdDef) Flags(as ...Arg) *CmdDef {
	for _, a := range as {
		a.setFlag(c.fs)
	}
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

func printUsage(cmd *CmdDef, cmds []*CmdDef) {
	prog := filepath.Base(os.Args[0])
	out := cmd.fs.Output()
	_, _ = fmt.Fprintln(out, "Usage:")
	for _, c := range cmds {
		if len(cmd.name) == 0 || slices.Equal(c.name, cmd.name) {
			_, _ = fmt.Fprintf(out, "  %s\t— %s\n", strings.TrimSpace(prog+" "+c.fs.Name()), c.help)
		}
	}
	_, _ = fmt.Fprintln(out, "  -help\tshow help")
	cmd.fs.PrintDefaults()
}

func unknownCommandErr(args []string) error {
	if len(args) == 0 {
		return errors.New("no default command")
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func unexpectedArgErr(cmd *CmdDef) error {
	if len(cmd.name) == 0 {
		return unknownCommandErr(cmd.fs.Args())
	}
	return fmt.Errorf("%s: unexpected argument %q", cmd.fs.Name(), cmd.fs.Arg(0))
}
