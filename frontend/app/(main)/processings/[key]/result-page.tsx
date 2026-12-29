import { Printer } from "lucide-react"
import { Button } from "@/components/ui/button"
import { printPage } from "@/lib/print-page"

/** The page a command made, as it will be printed. */
export function ResultPage({ html }: { html: string }) {
    return (
        <div className="space-y-3">
            <Button onClick={() => printPage(html)}><Printer className="mr-2 h-4 w-4" />Печать</Button>
            {/* No scripts, no origin: the page shows, nothing in it runs. */}
            <iframe title="Макет для печати" sandbox="" srcDoc={html} className="h-[36rem] w-full max-w-5xl rounded-md border bg-white" />
        </div>
    )
}
