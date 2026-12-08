// Package trusted lets the gateway run only the GraphQL documents registered at build time:
// a client sends the SHA-256 of a document instead of its text (Apollo's persisted-query wire
// format), so a stranger cannot make the gateway run a query nobody here wrote.
// Unlike APQ, a client cannot register a new document.
package trusted

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/errcode"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"github.com/vektah/gqlparser/v2/parser"
	"github.com/vektah/gqlparser/v2/validator"
	"github.com/vektah/gqlparser/v2/validator/rules"
)

// Documents is a gqlgen extension that swaps a request's hash for its registered document.
type Documents struct {
	byHash map[string]string
	fields map[string][]string // a document's root fields, which the rate limiter prices it by
	strict bool                // false (dev): a request without a hash may carry any query
	logger *slog.Logger
}

var (
	_ graphql.HandlerExtension          = (*Documents)(nil)
	_ graphql.OperationParameterMutator = (*Documents)(nil)
)

// New reads a manifest, {"<sha256 hex>": "<document>"}, which GraphQL Code Generator's
// persisted-documents output already is. It fails unless every key is its document's hash and
// every document is valid for schema under rules and holds exactly one operation (so its root
// fields do not depend on the operationName a client sends): a bad document is a build error,
// not a 500 on first use.
func New(manifest []byte, schema *ast.Schema, r *rules.Rules, strict bool, logger *slog.Logger) (*Documents, error) {
	var byHash map[string]string
	if err := json.Unmarshal(manifest, &byHash); err != nil {
		return nil, fmt.Errorf("trusted documents: %w", err)
	}
	fields := make(map[string][]string, len(byHash))
	for hash, text := range byHash {
		if sum := sha256.Sum256([]byte(text)); hash != hex.EncodeToString(sum[:]) {
			return nil, fmt.Errorf("trusted documents: key %.12s... is not the SHA-256 of its document", hash)
		}
		doc, err := parser.ParseQuery(&ast.Source{Input: text})
		if err != nil {
			return nil, fmt.Errorf("trusted documents: %.12s...: %w", hash, err)
		}
		if errs := validator.ValidateWithRules(schema, doc, r); len(errs) > 0 {
			return nil, fmt.Errorf("trusted documents: %.12s...: %w", hash, errs)
		}
		if len(doc.Operations) != 1 {
			return nil, fmt.Errorf("trusted documents: %.12s... holds %d operations, not 1", hash, len(doc.Operations))
		}
		fields[hash] = rootFields(doc.Operations[0].SelectionSet, nil)
	}
	return &Documents{byHash: byHash, fields: fields, strict: strict, logger: logger}, nil
}

// Fields returns the root fields of the document a request names by hash. ok is false for a
// hash nobody registered, and for no hash outside dev; no hash in dev gives (nil, true).
func (d *Documents) Fields(hash string) (fields []string, ok bool) {
	if hash == "" {
		return nil, !d.strict
	}
	fields, ok = d.fields[hash]
	return fields, ok
}

// rootFields appends the names (not aliases) of the fields in set, through fragments, leaving
// out __typename.
func rootFields(set ast.SelectionSet, names []string) []string {
	for _, s := range set {
		switch s := s.(type) {
		case *ast.Field:
			if !strings.HasPrefix(s.Name, "__") {
				names = append(names, s.Name)
			}
		case *ast.InlineFragment:
			names = rootFields(s.SelectionSet, names)
		case *ast.FragmentSpread:
			names = rootFields(s.Definition.SelectionSet, names) // set by validation
		}
	}
	return names
}

// ExtensionName names the extension for gqlgen.
func (*Documents) ExtensionName() string { return "TrustedDocuments" }

// Validate has nothing to check: the manifest was validated in New.
func (*Documents) Validate(graphql.ExecutableSchema) error { return nil }

// MutateOperationParameters runs before the request is parsed. With a hash the registered text
// always wins over whatever text came along.
func (d *Documents) MutateOperationParameters(ctx context.Context, p *graphql.RawParams) *gqlerror.Error {
	hash := Hash(p.Extensions)
	if hash == "" {
		if d.strict {
			return refuse("TRUSTED_DOCUMENT_REQUIRED", "send the sha256Hash of a registered document")
		}
		return nil
	}
	text, ok := d.byHash[hash]
	if !ok {
		d.logger.WarnContext(ctx, "graphql: unregistered document", "hash", hash[:min(len(hash), 64)]) // never the text
		return refuse("PERSISTED_QUERY_NOT_FOUND", "unknown document")
	}
	p.Query = text
	return nil
}

// Hash reads a request's document hash from its extensions. The rate limiter reads it through
// here too: two readers that disagree (on key case, say) would let a client be charged for one
// document and run another.
func Hash(extensions map[string]any) string {
	pq, _ := extensions["persistedQuery"].(map[string]any)
	hash, _ := pq["sha256Hash"].(string)
	return hash
}

func refuse(code, msg string) *gqlerror.Error {
	err := gqlerror.Errorf("%s", msg)
	errcode.Set(err, code)
	return err
}
