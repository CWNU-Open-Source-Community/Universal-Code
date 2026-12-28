package app

import (
	"flag"
	"io"
	"slices"
	"testing"
)

func TestReorderFlagsOptionTerminator(t *testing.T) {
	for _, tt := range []struct {
		name    string
		args    []string
		want    []string
		label   string
		verbose bool
		wantErr bool
	}{
		{name: "first", args: []string{"--", "--label", "--verbose"}, want: []string{"--label", "--verbose"}},
		{name: "last", args: []string{"item", "--"}, want: []string{"item"}},
		{name: "only", args: []string{"--"}},
		{name: "after mixed options", args: []string{"--label=a", "one", "-verbose", "two", "--", "--verbose=false", "--"},
			want: []string{"one", "two", "--verbose=false", "--"}, label: "a", verbose: true},
		{name: "option value is not terminator", args: []string{"one", "-label", "--", "-verbose", "two"},
			want: []string{"one", "two"}, label: "--", verbose: true},
		{name: "unknown after operand", args: []string{"one", "--other", "--", "--label"}, want: []string{"one", "--other", "--label"}},
		{name: "leading unknown still rejected", args: []string{"--other", "--", "one"}, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			label := fs.String("label", "", "")
			verbose := fs.Bool("verbose", false, "")
			err := fs.Parse(reorderFlags(tt.args, map[string]bool{"label": true, "verbose": false}))
			if (err != nil) != tt.wantErr {
				t.Fatalf("parse error: %v; want error: %t", err, tt.wantErr)
			}
			if err == nil && (!slices.Equal(fs.Args(), tt.want) || *label != tt.label || *verbose != tt.verbose) {
				t.Fatalf("got args=%q label=%q verbose=%t; want %q %q %t", fs.Args(), *label, *verbose, tt.want, tt.label, tt.verbose)
			}
		})
	}
}
