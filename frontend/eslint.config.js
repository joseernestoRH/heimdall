import js from "@eslint/js";
import nextPlugin from "@next/eslint-plugin-next";
import reactHooks from "eslint-plugin-react-hooks";
import globals from "globals";
import tseslint from "typescript-eslint";

export default tseslint.config(
  { ignores: [".next", "dist", "playwright-report", "test-results", "node_modules", "next-env.d.ts"] },
  {
    files: ["**/*.{ts,tsx}"],
    extends: [js.configs.recommended, ...tseslint.configs.strict],
    languageOptions: { ecmaVersion: 2023, globals: { ...globals.browser, ...globals.node } },
    plugins: { "react-hooks": reactHooks, "@next/next": nextPlugin },
    rules: {
      ...reactHooks.configs.recommended.rules,
      ...nextPlugin.configs.recommended.rules,
      ...nextPlugin.configs["core-web-vitals"].rules,
      "@typescript-eslint/no-unused-vars": ["error", { argsIgnorePattern: "^_", varsIgnorePattern: "^_" }],
      "no-restricted-syntax": [
        "error",
        {
          selector: "MemberExpression[object.name='process'][property.name='env'] Property[key.name=/^NEXT_PUBLIC_/]",
          message: "NEXT_PUBLIC_* values are public bundle values; do not put secrets or credentials there.",
        },
        {
          selector: "MemberExpression[object.object.name='process'][object.property.name='env'][property.name=/^NEXT_PUBLIC_/]",
          message: "NEXT_PUBLIC_* values are public bundle values; do not put secrets or credentials there.",
        },
      ],
    },
  },
  {
    files: ["src/**/*.test.{ts,tsx}", "e2e/**/*.ts", "src/test/**/*.{ts,tsx}"],
    rules: {
      "@typescript-eslint/no-non-null-assertion": "off",
      "@next/next/no-html-link-for-pages": "off",
    },
  },
  {
    files: [
      "src/components/ui/**/*.tsx",
      "src/components/states/Notice.tsx",
      "src/identity/**/*.tsx",
      "src/theme/**/*.tsx",
      "src/test/**/*.tsx",
      "src/lib/searchParams.ts",
      "src/lib/timeWindow.ts",
    ],
    rules: {
      // Context/providers and URL hooks intentionally re-export helpers.
    },
  },
);
