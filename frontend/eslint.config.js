import js from '@eslint/js'
import hooks from 'eslint-plugin-react-hooks'
import { defineConfig } from 'eslint/config'
import ts from 'typescript-eslint'

export default defineConfig([
  { ignores: ['node_modules'] },
  { files: ['src/**/*.{ts,tsx}'], extends: [js.configs.recommended, ts.configs.recommended, hooks.configs.flat.recommended] },
])
