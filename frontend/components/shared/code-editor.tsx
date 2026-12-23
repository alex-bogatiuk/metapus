"use client"

import dynamic from "next/dynamic"
import type { EditorProps } from "@monaco-editor/react"
import { Loader2 } from "lucide-react"

const MonacoEditor = dynamic(() => import("@/components/shared/monaco-editor"), {
  ssr: false,
  loading: () => <CodeEditorLoading />,
})

function CodeEditorLoading() {
  return (
    <div className="flex h-full items-center gap-2 p-3 text-xs text-muted-foreground">
      <Loader2 className="h-3 w-3 animate-spin" />
      Загрузка редактора…
    </div>
  )
}

/** The Monaco code editor. Its code loads when the first editor is rendered. */
export function CodeEditor(props: EditorProps) {
  return <MonacoEditor loading={<CodeEditorLoading />} {...props} />
}
