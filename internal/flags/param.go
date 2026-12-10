package flags

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
)

// Arg can be bound as a named flag or as a positional argument.
type Arg interface {
	Register(*flag.FlagSet)
	Parse(string) error
	reset()
	usage() (name, help string)
}

// Param binds a command-line value to To using Decode for either spelling.
type Param[T any] struct {
	To     *T
	Name   string
	Def    T
	Help   string
	Decode func(string) (T, error)
}

func Flag(to *bool, name, help string) Param[bool] {
	return Param[bool]{To: to, Name: name, Help: help, Decode: strconv.ParseBool}
}

func Path(to *string, name, help, def string) Param[string] {
	return Param[string]{To: to, Name: name, Def: def, Help: help, Decode: parsePath}
}

func parsePath(value string) (string, error) {
	if value == "" {
		return "", errors.New("path is empty")
	}
	return value, nil
}

func (p Param[T]) reset()                  { *p.To = p.Def }
func (p Param[T]) usage() (string, string) { return p.Name, p.Help }

func (p Param[T]) Parse(raw string) error {
	value, err := p.Decode(raw)
	if err != nil {
		return err
	}
	*p.To = value
	return nil
}

func (p Param[T]) Register(fs *flag.FlagSet) {
	p.reset()
	if _, ok := any(p.To).(*bool); ok {
		fs.BoolFunc(p.Name, p.Help, p.Parse)
	} else {
		fs.Func(p.Name, p.Help, p.Parse)
	}
	fs.Lookup(p.Name).DefValue = fmt.Sprint(p.Def)
}
