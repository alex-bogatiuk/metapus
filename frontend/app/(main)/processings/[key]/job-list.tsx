"use client"

import Link from "next/link"
import useSWR from "swr"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { processingsApi, type ProcessingMetadata } from "@/lib/api/processings"
import { formatDateTime } from "@/lib/format"
import { isActiveJob, jobStatusLabel, jobStatusTone, jobUrl } from "@/lib/processing-jobs"

const JOURNAL_SIZE = 50

/** The user's background runs. An administrator gets everyone's, with authors. */
export function JobList({ meta }: { meta: ProcessingMetadata }) {
    const { data, error } = useSWR(["processing-jobs", meta.key], () => processingsApi.jobs(meta.key, 0, JOURNAL_SIZE),
        { refreshInterval: jobs => jobs?.some(job => isActiveJob(job.status)) ? 3000 : 0 })
    if (error) return <p role="alert">Не удалось загрузить список запусков.</p>
    if (!data?.length) return null
    const labels = new Map(meta.commands.map(command => [command.key, command.label]))
    const authors = data.some(job => job.authorName)
    const files = data.some(job => job.fileName)
    return (
        <section className="space-y-2" aria-labelledby="processing-jobs">
            <h2 id="processing-jobs" className="font-medium">{authors ? "Запуски" : "Мои запуски"}</h2>
            <Table>
                <TableHeader>
                    <TableRow>
                        <TableHead>Запущено</TableHead>
                        <TableHead>Команда</TableHead>
                        {authors && <TableHead>Автор</TableHead>}
                        {files && <TableHead>Файл</TableHead>}
                        <TableHead>Статус</TableHead>
                        <TableHead className="text-right">Применено</TableHead>
                        <TableHead className="text-right">Ошибок</TableHead>
                        <TableHead>Итог</TableHead>
                    </TableRow>
                </TableHeader>
                <TableBody>
                    {data.map(job => (
                        <TableRow key={job.id}>
                            <TableCell className="tabular-nums">
                                <Link className="hover:underline" href={jobUrl(meta.url, job.command, job.id)}>{formatDateTime(job.createdAt)}</Link>
                            </TableCell>
                            <TableCell>{labels.get(job.command) ?? job.command}</TableCell>
                            {authors && <TableCell>{job.authorName}</TableCell>}
                            {files && <TableCell className="max-w-48 truncate" title={job.fileName}>{job.fileName}</TableCell>}
                            <TableCell><Badge variant={jobStatusTone(job.status)}>{jobStatusLabel(job.status)}</Badge></TableCell>
                            <TableCell className="text-right tabular-nums">{job.progress.applied}</TableCell>
                            <TableCell className="text-right tabular-nums">{job.progress.errorCount}</TableCell>
                            <TableCell className="max-w-64 truncate" title={job.message}>{job.message}</TableCell>
                        </TableRow>
                    ))}
                </TableBody>
            </Table>
            {data.length === JOURNAL_SIZE && <p className="text-xs text-muted-foreground">Показаны последние {JOURNAL_SIZE} запусков</p>}
        </section>
    )
}
