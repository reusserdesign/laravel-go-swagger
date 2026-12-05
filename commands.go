package swagger

import (
	"context"
	"flag"

	laravel "go.laravel.com"
	"go.laravel.com/console"
)

// GenerateDocs is l5-swagger:generate, which writes a documentation's
// document: the default one, the one named, or with --all, every one.
type GenerateDocs struct {
	all bool
}

// Name returns l5-swagger:generate.
func (*GenerateDocs) Name() string { return "l5-swagger:generate" }

// Description returns the command's summary.
func (*GenerateDocs) Description() string { return "Regenerate docs" }

// Flags declares --all.
func (c *GenerateDocs) Flags(f *flag.FlagSet) {
	f.BoolVar(&c.all, "all", false, "Regenerate every documentation")
}

// Arguments declares the optional documentation name.
func (*GenerateDocs) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "documentation", Description: "The documentation to regenerate, the default one unless given"}}
}

// Run regenerates the documentations.
func (c *GenerateDocs) Run(ctx context.Context, out *console.Console) error {
	docs := From(ctx)
	names := []string{docs.config.Default}
	switch {
	case c.all:
		names = names[:0]
		for _, doc := range docs.config.Documentations {
			names = append(names, doc.Name)
		}
	case len(out.Args) > 0 && out.Args[0] != "":
		names = out.Args[:1]
	}

	for _, name := range names {
		out.Info("Regenerating docs " + name)
		if err := docs.Generate(ctx, name); err != nil {
			return err
		}
	}

	return nil
}
