/**
 * Monaco bundled with the application and handed to @monaco-editor/react, whose
 * loader otherwise fetches it from a CDN. Import only through CodeEditor: that
 * keeps Monaco in a chunk loaded when the first editor opens.
 *
 * Only the languages our editors use are included. A new language needs its
 * contribution here and, if it has a language service, its worker below.
 */

import Editor, { loader } from "@monaco-editor/react"
import * as monaco from "monaco-editor/esm/vs/editor/editor.api.js"
import "monaco-editor/esm/vs/editor/edcore.main.js"
import "monaco-editor/esm/vs/basic-languages/go/go.contribution.js"
import "monaco-editor/esm/vs/basic-languages/handlebars/handlebars.contribution.js"
import "monaco-editor/esm/vs/language/html/monaco.contribution.js"

self.MonacoEnvironment = {
  getWorker(_moduleId, label) {
    // The HTML language service also serves Handlebars templates.
    if (label === "html" || label === "handlebars") {
      return new Worker(new URL("monaco-editor/esm/vs/language/html/html.worker.js", import.meta.url), { type: "module", name: label })
    }
    return new Worker(new URL("monaco-editor/esm/vs/editor/editor.worker.js", import.meta.url), { type: "module", name: label })
  },
}

loader.config({ monaco })

export default Editor
