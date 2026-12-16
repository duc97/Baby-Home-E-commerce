import { createHash } from 'node:crypto'
import type { CodegenConfig } from '@graphql-codegen/cli'

// The gateway's schema is the single source of truth: gqlgen generates the Go server from it,
// this generates the TypeScript types and typed documents (docs/backend-plan.html §3.2).
// Documents are written in the apps; add a glob here for each new app. Their persisted-documents
// manifest is what the gateway registers as its trusted documents (docs/backend-plan.html §3.4).
const config: CodegenConfig = {
  schema: '../../backend/services/gateway/graph/schema/*.graphqls',
  documents: ['../../apps/storefront/lib/api/queries.ts'],
  generates: {
    'src/generated/': {
      preset: 'client',
      presetConfig: {
        fragmentMasking: false,
        persistedDocuments: {
          mode: 'replaceDocumentWithHash',
          // The gateway reads Apollo's persisted-query hash: bare hex, not the preset's "sha256:<hex>".
          hashAlgorithm: (document: string) => createHash('sha256').update(document).digest('hex'),
        },
      },
      config: {
        documentMode: 'string',
        // Int64 (VND) is a JSON number: safe up to 2^53, far above any price or order total.
        scalars: { Int64: 'number' },
        enumsAsTypes: true,
        useTypeImports: true,
      },
    },
  },
}

export default config
