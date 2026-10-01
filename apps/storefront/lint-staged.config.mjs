// Scoped to apps/storefront only — this is a per-app config, not repo-wide.
// _prototype/** is legacy reference code, intentionally excluded (see CLAUDE.md).
const config = {
  "!(_prototype)/**/*.{ts,tsx,js,jsx}": ["prettier --write", "eslint --fix --no-warn-ignored"],
  "!(_prototype)/**/*.{json,css}": ["prettier --write"],
};

export default config;
