"use client"

import { useCallback, useRef, useEffect, useState } from "react"
import type { OnMount, Monaco } from "@monaco-editor/react"
import type { editor, languages, IRange } from "monaco-editor"
import { CodeEditor } from "@/components/shared/code-editor"

// ── Types ────────────────────────────────────────────────────────────

interface CelField {
  name: string
  label?: string
  type: string
}

interface CelEditorProps {
  value: string
  onChange: (value: string) => void
  /** Available document fields for autocomplete */
  fields?: CelField[]
  placeholder?: string
  /** Height in pixels (default 80) */
  height?: number
  readOnly?: boolean
  className?: string
}

// ── CEL language tokens ─────────────────────────────────────────────

const CEL_KEYWORDS = [
  "true", "false", "null", "in", "has", "size", "type",
  "matches", "startsWith", "endsWith", "contains",
  "int", "uint", "double", "string", "bool", "bytes",
  "list", "map", "timestamp", "duration",
]

const CEL_OPERATORS = ["&&", "||", "!", "==", "!=", "<", ">", "<=", ">=", "+", "-", "*", "/", "%", "?", ":"]

// ── Component ────────────────────────────────────────────────────────

export function CelEditor({
  value,
  onChange,
  fields = [],
  placeholder = 'doc.amount > 10000 && doc.posted == false',
  height = 80,
  readOnly = false,
  className,
}: CelEditorProps) {
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null)
  // State, not a ref: completions are registered once Monaco has loaded.
  const [monaco, setMonaco] = useState<Monaco | null>(null)
  const disposablesRef = useRef<{ dispose(): void }[]>([])

  const registerCelLanguage = useCallback((monaco: Monaco) => {
    // Register language only once
    if (monaco.languages.getLanguages().some((l: { id: string }) => l.id === "cel")) return

    monaco.languages.register({ id: "cel" })

    // Syntax highlighting (monarch tokenizer)
    monaco.languages.setMonarchTokensProvider("cel", {
      keywords: CEL_KEYWORDS,
      operators: CEL_OPERATORS,
      tokenizer: {
        root: [
          // Identifiers & keywords
          [/[a-zA-Z_]\w*/, {
            cases: {
              "@keywords": "keyword",
              "@default": "identifier",
            },
          }],
          // Numbers
          [/\d+(\.\d+)?([eE][+-]?\d+)?/, "number"],
          // Strings
          [/"([^"\\]|\\.)*"/, "string"],
          [/'([^'\\]|\\.)*'/, "string"],
          // Operators
          [/[<>!=]=?/, "operator"],
          [/[&|]{2}/, "operator"],
          [/[+\-*/%]/, "operator"],
          // Delimiters
          [/[()[\]{}.,?:]/, "delimiter"],
          // Whitespace
          [/\s+/, "white"],
          // Comments
          [/\/\/.*$/, "comment"],
        ],
      },
    })

    // Language configuration (brackets, auto-closing)
    monaco.languages.setLanguageConfiguration("cel", {
      brackets: [
        ["(", ")"],
        ["[", "]"],
        ["{", "}"],
      ],
      autoClosingPairs: [
        { open: "(", close: ")" },
        { open: "[", close: "]" },
        { open: "{", close: "}" },
        { open: '"', close: '"' },
        { open: "'", close: "'" },
      ],
      surroundingPairs: [
        { open: "(", close: ")" },
        { open: "[", close: "]" },
        { open: '"', close: '"' },
      ],
    })
  }, [])

  // Register autocomplete when Monaco loads, update it when fields change
  useEffect(() => {
    if (!monaco) return

    // Dispose previous completions
    disposablesRef.current.forEach((d) => d.dispose())
    disposablesRef.current = []

    const provider = monaco.languages.registerCompletionItemProvider("cel", {
      triggerCharacters: [".", " "],
      provideCompletionItems: (model: editor.ITextModel, position: { lineNumber: number; column: number }) => {
        // Providers are global to the language: answer only for this editor.
        if (model !== editorRef.current?.getModel()) return { suggestions: [] }

        const word = model.getWordUntilPosition(position)
        const range = {
          startLineNumber: position.lineNumber,
          endLineNumber: position.lineNumber,
          startColumn: word.startColumn,
          endColumn: word.endColumn,
        }

        // Check if typing after "doc."
        const lineContent = model.getLineContent(position.lineNumber)
        const textBefore = lineContent.substring(0, position.column - 1)
        const afterDoc = textBefore.endsWith("doc.")

        const suggestions: languages.CompletionItem[] = []

        if (afterDoc) {
          // Suggest document fields
          for (const field of fields) {
            suggestions.push({
              label: field.name,
              kind: monaco.languages.CompletionItemKind.Field,
              detail: `${field.type}${field.label ? ` — ${field.label}` : ""}`,
              insertText: field.name,
              range: range as IRange,
            } as languages.CompletionItem)
          }
        } else {
          // Suggest "doc" prefix
          suggestions.push({
            label: "doc",
            kind: monaco.languages.CompletionItemKind.Variable,
            detail: "Документ",
            insertText: "doc",
            range: range as IRange,
          } as languages.CompletionItem)

          // Suggest "action" variable
          suggestions.push({
            label: "action",
            kind: monaco.languages.CompletionItemKind.Variable,
            detail: "Действие (create, read, update, delete, post, unpost)",
            insertText: "action",
            range: range as IRange,
          } as languages.CompletionItem)

          // Suggest keywords
          for (const kw of CEL_KEYWORDS) {
            suggestions.push({
              label: kw,
              kind: monaco.languages.CompletionItemKind.Keyword,
              insertText: kw,
              range: range as IRange,
            } as languages.CompletionItem)
          }

          // Suggest doc.field snippets
          for (const field of fields) {
            suggestions.push({
              label: `doc.${field.name}`,
              kind: monaco.languages.CompletionItemKind.Snippet,
              detail: `${field.type}${field.label ? ` — ${field.label}` : ""}`,
              insertText: `doc.${field.name}`,
              range: range as IRange,
            } as languages.CompletionItem)
          }
        }

        return { suggestions }
      },
    })

    disposablesRef.current.push(provider)

    return () => {
      disposablesRef.current.forEach((d) => d.dispose())
      disposablesRef.current = []
    }
  }, [fields, monaco])

  const handleMount: OnMount = (editor, monaco) => {
    editorRef.current = editor

    registerCelLanguage(monaco)
    setMonaco(monaco)

    // Configure editor-level options
    editor.updateOptions({
      minimap: { enabled: false },
      scrollBeyondLastLine: false,
      lineNumbers: "off",
      glyphMargin: false,
      folding: false,
      lineDecorationsWidth: 8,
      lineNumbersMinChars: 0,
      renderLineHighlight: "none",
      overviewRulerBorder: false,
      overviewRulerLanes: 0,
      hideCursorInOverviewRuler: true,
      scrollbar: {
        vertical: "hidden",
        horizontal: "auto",
        verticalScrollbarSize: 0,
      },
      wordWrap: "on",
      fontSize: 12,
      fontFamily: "var(--font-mono, 'JetBrains Mono', 'Fira Code', monospace)",
      tabSize: 2,
      padding: { top: 8, bottom: 8 },
      readOnly,
      placeholder,
    })
  }

  return (
    <div className={className}>
      <CodeEditor
        height={height}
        language="cel"
        value={value}
        onChange={(v) => onChange(v ?? "")}
        onMount={handleMount}
        theme="vs"
        options={{
          minimap: { enabled: false },
          scrollBeyondLastLine: false,
          lineNumbers: "off",
          wordWrap: "on",
          fontSize: 12,
          readOnly,
        }}
      />
    </div>
  )
}
