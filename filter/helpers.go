package filter

import (
	"context"
	"fmt"
)

// AppendConditions compiles the provided filters and appends the resulting SQL fragments and args.
func AppendConditions(ctx context.Context, engine *Engine, filters []string, dialect DialectName, where *[]string, args *[]any) error {
	return AppendConditionsWithOptions(ctx, engine, filters, RenderOptions{Dialect: dialect}, where, args)
}

// AppendConditionsWithOptions is AppendConditions with full control over how
// the conditions render, such as routing content search at an index.
func AppendConditionsWithOptions(ctx context.Context, engine *Engine, filters []string, opts RenderOptions, where *[]string, args *[]any) error {
	for _, filterStr := range filters {
		opts.PlaceholderOffset = len(*args)
		stmt, err := engine.CompileToStatement(ctx, filterStr, opts)
		if err != nil {
			return err
		}
		if stmt.SQL == "" {
			continue
		}
		*where = append(*where, fmt.Sprintf("(%s)", stmt.SQL))
		*args = append(*args, stmt.Args...)
	}
	return nil
}
