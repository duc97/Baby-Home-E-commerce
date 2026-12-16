import { defineConfig, globalIgnores } from "eslint/config";
import nextVitals from "eslint-config-next/core-web-vitals";
import nextTs from "eslint-config-next/typescript";
import prettierConfig from "eslint-config-prettier";

const eslintConfig = defineConfig([
  ...nextVitals,
  ...nextTs,
  // Must be last: disables ESLint stylistic rules that would otherwise
  // fight with Prettier over formatting.
  prettierConfig,
  // Raw HTML is how an injected string becomes script (docs/admin-security-plan.html P1); only components/seo/JsonLd.tsx may.
  { rules: { "react/no-danger": "error" } },
  // Override default ignores of eslint-config-next.
  { files: ["components/seo/JsonLd.tsx"], rules: { "react/no-danger": "off" } },
  globalIgnores([
    // Default ignores of eslint-config-next:
    ".next/**",
    "out/**",
    "build/**",
    "next-env.d.ts",
    // Reference-only prototype (plain HTML/CSS/vanilla JS), not part of the Next.js app.
    "_prototype/**",
  ]),
]);

export default eslintConfig;
