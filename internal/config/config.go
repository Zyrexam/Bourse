

package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"text/tabwriter"
	"time"
)


type Env struct {
	lookup func(string) (string, bool)
	vars   []variable
	errs   []error
}


type variable struct{ name, def, help string }


func New(lookup func(string) (string, bool)) *Env {
	return &Env{lookup: lookup}
}


func (e *Env) String(name, def, help string) string {
	e.vars = append(e.vars, variable{name, def, help})
	if v, ok := e.lookup(name); ok && v != "" {
		return v
	}
	return def
}


func (e *Env) Secret(name, help string) string {
	e.vars = append(e.vars, variable{name, "(secret)", help})
	v, ok := e.lookup(name)
	if !ok || v == "" {
		e.errs = append(e.errs, fmt.Errorf("%s isn't set: it's %s", name, help))
	}
	return v
}


func (e *Env) Int(name string, def int, help string) int {
	s := e.String(name, strconv.Itoa(def), help)
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		e.errs = append(e.errs, fmt.Errorf("%s is %q, and it must be a whole number above zero", name, s))
	}
	return n
}


func (e *Env) Float(name string, def float64, help string) float64 {
	s := e.String(name, strconv.FormatFloat(def, 'f', -1, 64), help)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f <= 0 {
		e.errs = append(e.errs, fmt.Errorf("%s is %q, and it must be a number above zero", name, s))
	}
	return f
}


func (e *Env) Duration(name string, def time.Duration, help string) time.Duration {
	s := e.String(name, def.String(), help)
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		e.errs = append(e.errs, fmt.Errorf("%s is %q, and it must be a duration like 10s", name, s))
	}
	return d
}


func (e *Env) Err() error {
	return errors.Join(e.errs...)
}


func (e *Env) Usage(w io.Writer) {
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, v := range e.vars {
		fmt.Fprintf(tw, "  %s\t%s\t%s\n", v.name, v.def, v.help)
	}
	tw.Flush()
}



func (e *Env) Check(program string, args []string) {
	if slices.Contains(args, "-h") || slices.Contains(args, "--help") {
		fmt.Printf("%s reads its settings from the environment:\n", program)
		e.Usage(os.Stdout)
		os.Exit(0)
	}
	if err := e.Err(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", program, err)
		os.Exit(2)
	}
}
