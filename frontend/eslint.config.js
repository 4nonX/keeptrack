import js from '@eslint/js'
import hooks from 'eslint-plugin-react-hooks'
import { defineConfig } from 'eslint/config'
import ts from 'typescript-eslint'

export default defineConfig([
  { ignores: ['node_modules'] },
  { files: ['src/**/*.{ts,tsx}'], extends: [js.configs.recommended, ts.configs.recommended, hooks.configs.flat.recommended] },
  {
    // Pages are put together from the components in src/components/ui, so that the same thing looks the same everywhere.
    files: ['src/**/*.tsx'],
    ignores: ['src/components/ui/**'],
    rules: {
      'no-restricted-syntax': [
        'error',
        { selector: 'JSXOpeningElement[name.name="select"]', message: 'Use Select from components/ui/field.' },
        { selector: 'JSXAttribute[name.name="className"] > Literal[value=/(^| )(button|icon-button|link|field|check|actions|list|section-head|notice|tabs|segments)( |$)/]', message: 'Use the component from components/ui that has this class.' },
        { selector: 'JSXOpeningElement[name.name="input"] > JSXAttribute[name.name="type"][value.value="file"]', message: 'Use FileButton from components/ui/button.' },
        { selector: 'JSXAttribute[name.name="style"] Literal[value=/(px|rem|#)/]', message: 'Use the names in styles/tokens.css.' },
        { selector: 'JSXOpeningElement[name.name="button"]', message: 'Use Button, IconButton or TextButton from components/ui/button.' },
      ],
    },
  },
])
