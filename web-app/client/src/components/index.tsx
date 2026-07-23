import { API_URL } from "@/config"
import clsx from "clsx"
import { useEffect, useState } from "react"

export type CardProps = {
    title: string
    open: boolean
    children: React.ReactNode
}

export function Card({ open, title, children }: CardProps) {
    return (
        <div className="w-full border-3 border-black rounded-lg shadow bg-white">
            <div
                className={clsx(
                    "w-full py-4 px-4 bg-blue-100",
                    open
                        ? "rounded-t-[calc(var(--radius-lg)-3px)]"
                        : "rounded-[calc(var(--radius-lg)-3px)]",
                )}
            >
                <h1 className="w-fit font-semibold text-lg">{title}</h1>
            </div>

            {open && children}
        </div>
    )
}

export type SettingsProps = {
    openAiApiKey: string | null
}

export function Settings({ openAiApiKey }: SettingsProps) {
    let maskedOpenAiApiKey: null | string = null
    if (openAiApiKey !== null) {
        maskedOpenAiApiKey = openAiApiKey.slice(0, 4) + "..." + openAiApiKey.slice(-4)
    }

    const [showInput, setShowInput] = useState(openAiApiKey === null)

    return (
        <Card open={true} title="Settings">
            <form action="/settings" method="POST" className="flex flex-col gap-4 px-4 py-6">
                <div className="flex flex-col gap-1">
                    <label htmlFor="openai-api-key" className="label">
                        OpenAI API key
                    </label>
                    {showInput ? (
                        <input
                            type="password"
                            id="openai-api-key"
                            name="openai-api-key"
                            placeholder="Enter OpenAI API key"
                            className="input"
                            defaultValue={openAiApiKey || ""}
                        />
                    ) : (
                        <div className="w-full h-12 px-4 rounded-lg border-3 border-black text-normal text-black flex items-center">
                            {maskedOpenAiApiKey}
                        </div>
                    )}
                </div>

                {showInput ? (
                    <button
                        type="submit"
                        className="w-fit h-12 px-8 bg-blue-500 text-white font-semibold btn"
                    >
                        Save
                    </button>
                ) : (
                    <button
                        type="button"
                        className="w-fit h-12 px-8 bg-blue-500 text-white font-semibold btn"
                        onClick={(e) => {
                            e.preventDefault()
                            setShowInput(true)
                        }}
                    >
                        Modify
                    </button>
                )}
            </form>
        </Card>
    )
}

export const targets = ["readme", "blog", "x_post", "linkedin_post", "ask"] as const
export const sources = ["clone", "diffs"] as const

export type Target = (typeof targets)[number]
export type Source = (typeof sources)[number]

export function toTitleCase(str: string): string {
    if (str.length === 0) {
        return ""
    }
    let n = str[0].toUpperCase()
    for (let i = 1; i < str.length;) {
        if (str[i] === "_") {
            n += " "
            if (i + 1 < str.length) {
                n += str[i + 1].toUpperCase()
                i += 2
                continue
            }
        } else {
            n += str[i]
        }
        i += 1
    }
    return n
}

export function sessionTitle(
    target: Target,
    source: Source,
    repoOwner: string,
    repoName: string,
): string {
    return toTitleCase(target) + " • " + toTitleCase(source) + " • " + repoOwner + "/" + repoName
}

export type RepositoryFormProps = {
    open?: boolean
    target: Target
    source: Source
}

export function RepositoryForm({ open = true, target, source }: RepositoryFormProps) {
    return (
        <>
            <div className="w-full flex border-3 border-black rounded-lg shadow bg-white">
                {targets.map((t) => {
                    let href: string
                    if (t === "readme") {
                        href = "?target=readme&source=clone"
                    } else {
                        href = "?target=" + t + "&source=" + source
                    }

                    return (
                        <a
                            href={href}
                            key={t}
                            type="button"
                            className={clsx(
                                "w-full h-12 not-last:border-r-3 border-black font-semibold",
                                "first:rounded-l-[calc(var(--radius-lg)-3px)] last:rounded-r-[calc(var(--radius-lg)-3px)]",
                                "flex items-center justify-center",
                                target === t
                                    ? "bg-blue-500 text-white"
                                    : "hover:bg-blue-200 text-black",
                            )}
                        >
                            {toTitleCase(t)}
                        </a>
                    )
                })}
            </div>

            <div className="w-full flex border-3 border-black rounded-lg shadow bg-white">
                {sources.map((t) => {
                    const disabled = t === "diffs" && target === "readme"
                    const href = disabled ? "" : "?target=" + target + "&source=" + t

                    return (
                        <a
                            href={href}
                            aria-disabled={disabled}
                            key={t}
                            type="button"
                            className={clsx(
                                "w-full h-12 not-last:border-r-3 border-black font-semibold",
                                "first:rounded-l-[calc(var(--radius-lg)-3px)] last:rounded-r-[calc(var(--radius-lg)-3px)]",
                                "flex items-center justify-center",
                                source === t
                                    ? "bg-blue-500 text-white"
                                    : "hover:bg-blue-200 text-black",
                                disabled && "cursor-not-allowed pointer-events-none",
                            )}
                        >
                            {toTitleCase(t)}
                        </a>
                    )
                })}
            </div>

            <Card open={open} title="Select a repository">
                <form
                    className="w-full flex flex-col gap-8 px-4 py-6"
                    method="POST"
                    action="/confirm-files"
                >
                    <input type="hidden" name="target" value={target} />
                    <input type="hidden" name="source" value={source} />

                    <div className="w-full flex flex-col gap-1">
                        <label htmlFor="repo-owner" className="label">
                            GitHub repo owner
                        </label>
                        <input
                            type="text"
                            id="repo-owner"
                            name="repo-owner"
                            placeholder="Enter GitHub repo owner"
                            className="input"
                            required
                        />
                    </div>

                    <div className="w-full flex flex-col gap-1">
                        <label htmlFor="repo-owner" className="label">
                            GitHub repo name
                        </label>
                        <input
                            type="text"
                            id="repo-name"
                            name="repo-name"
                            placeholder="Enter GitHub repo name"
                            className="input"
                            required
                        />
                    </div>

                    {source === "diffs" && (
                        <div className="w-full flex flex-col gap-1">
                            <label htmlFor="commits-count" className="label">
                                Number of commits
                            </label>
                            <input
                                type="number"
                                id="commits-count"
                                name="commits-count"
                                placeholder="Enter number of commits"
                                className="input"
                                required
                            />
                        </div>
                    )}

                    <button type="submit" className="btn blue w-fit px-4 h-12">
                        Generate
                    </button>
                </form>
            </Card>
        </>
    )
}

type CheckboxProps = {
    checked: boolean
    toggle: (next: boolean) => void
}

function Checkbox({ checked, toggle }: CheckboxProps) {
    return (
        <div
            className={clsx(
                "relative size-5 justify-self-center flex items-center justify-center",
                "border-3 border-black text-white rounded-md",
                checked ? "bg-blue-500" : "bg-white",
            )}
        >
            {checked && (
                <svg
                    xmlns="http://www.w3.org/2000/svg"
                    fill="none"
                    viewBox="0 0 24 24"
                    strokeWidth="4"
                    stroke="currentColor"
                    className="size-3 absolute pointer-events-none"
                >
                    <path strokeLinecap="round" strokeLinejoin="round" d="m4.5 12.75 6 6 9-13.5" />
                </svg>
            )}

            <input
                type="checkbox"
                className="absolute -inset-2 opacity-0 cursor-pointer"
                checked={checked}
                onChange={() => toggle(!checked)}
            />
        </div>
    )
}

async function apiGetTokenCount(
    sessionId: string,
    includedChanges?: number[][],
    includedFiles?: string[],
    userPrompt?: string,
): Promise<number | null> {
    if (includedFiles === undefined && includedChanges === undefined) {
        throw new Error("At least one of includedFiles or includedChanges must be provided")
    }

    type RequestBody = {
        session_id: string
        included_changes?: number[][]
        included_files?: string[]
        user_prompt?: string
    }

    const requestBody: RequestBody = {
        session_id: sessionId,
    }
    if (includedChanges !== undefined) {
        requestBody.included_changes = includedChanges
    }
    if (includedFiles !== undefined) {
        requestBody.included_files = includedFiles
    }
    if (userPrompt !== undefined) {
        requestBody.user_prompt = userPrompt
    }

    const response = await fetch(`${API_URL}/api/generate-prompt`, {
        method: "POST",
        credentials: "include",
        headers: {
            "Content-Type": "application/json",
        },
        body: JSON.stringify(requestBody),
    })

    if (!response.ok) {
        console.log(response.status, await response.text())
        return null
    }

    const responseBody: { token_count: number } = await response.json()
    return responseBody.token_count
}

export type File = {
    name: string
    fullpath: string
    ignored: boolean
    size: number
}

function formatBytes(bytes: number, decimals = 2) {
    if (bytes === 0) return "0 B"

    const k = 1024
    const dm = decimals < 0 ? 0 : decimals
    const sizes = ["B", "KB", "MB", "GB", "TB", "PB", "EB", "ZB", "YB"]

    const i = Math.floor(Math.log(bytes) / Math.log(k))
    return parseFloat((bytes / Math.pow(k, i)).toFixed(dm)) + " " + sizes[i]
}

export type ConfirmFilesFormProps = {
    open?: boolean
    files: File[]
    sessionId: string
}

export function ConfirmFilesForm({
    open = true,
    files: filesProp,
    sessionId,
}: ConfirmFilesFormProps) {
    const [files, setFiles] = useState(filesProp)
    const [tokenCount, setTokenCount] = useState<number | null>(null)

    function toggleIgnored(index: number) {
        setFiles((files) => {
            const newFiles = [...files]
            newFiles[index].ignored = !newFiles[index].ignored
            return newFiles
        })
    }

    async function onSubmit(e: React.SubmitEvent<HTMLFormElement>) {
        e.preventDefault()

        const includedFiles: string[] = []
        for (const file of files) {
            if (!file.ignored) {
                includedFiles.push(file.fullpath)
            }
        }

        const data = new FormData(e.target)
        const userPrompt = data.get("user-prompt")?.toString()
        const tokenCount = await apiGetTokenCount(sessionId, undefined, includedFiles, userPrompt)
        setTokenCount(tokenCount)
    }

    return (
        <Card open={open} title="Confirm included files">
            <form
                className="w-full px-4 py-6"
                method="POST"
                action="/confirm-prompt"
                onSubmit={onSubmit}
            >
                <ul className="w-full grid grid-cols-[auto_1fr_auto] gap-x-4">
                    <li className="w-full grid grid-cols-subgrid col-span-full font-semibold text-md text-black">
                        <p>Included</p>
                        <p>Name</p>
                        <p>Size</p>
                    </li>

                    <div className="w-full col-span-full h-[3px] bg-black mt-2 mb-4"></div>

                    {files.map((file, i) => {
                        let nameShort = file.name
                        if (nameShort.length > 15) {
                            nameShort = nameShort.substring(0, 15) + "..."
                        }
                        return (
                            <li className="w-full grid grid-cols-subgrid col-span-full items-center not-last:mb-2">
                                <Checkbox checked={!file.ignored} toggle={() => toggleIgnored(i)} />
                                <p>{nameShort}</p>
                                <p>{formatBytes(file.size)}</p>
                            </li>
                        )
                    })}
                </ul>

                <div className="w-full mt-8 flex flex-col gap-1">
                    <label htmlFor="user-prompt" className="">
                        Specify the intentions of the post
                    </label>
                    <textarea
                        id="user-prompt"
                        name="user-prompt"
                        className="w-full min-h-20 rounded-lg border-3 border-black px-4 py-2"
                    ></textarea>
                </div>

                <button type="submit" className="btn blue w-fit mt-8 px-4 h-12">
                    Generate prompt
                </button>

                {tokenCount !== null && (
                    <div className="w-full mt-4 flex flex-col gap-1">
                        <p>Token count: {tokenCount}</p>
                        <a
                            href={`/result?session_id=${sessionId}`}
                            className="btn blue w-fit mt-8 px-4 h-12 flex items-center justify-center"
                        >
                            Proceed
                        </a>
                    </div>
                )}
            </form>
        </Card>
    )
}

export type Change = {
    status: string
    path: string
    oldPath: string
}

export type Commit = {
    hash: string
    message: string
    date: Date
    changes: Change[]
}

type CommitProps = {
    commit: Commit
    commitIndex: number
    checks: boolean[]
    onCheck: (commitIndex: number, changeIndex: number) => void
}

function Commit({ commit, commitIndex, checks, onCheck }: CommitProps) {
    const date = new Date(commit.date).toLocaleString("en-GB", {
        day: "2-digit",
        month: "2-digit",
        year: "numeric",
        hour: "2-digit",
        minute: "2-digit",
    })

    return (
        <li>
            <div className="w-full flex flex-col">
                <p className="text-sm text-gray-700">
                    {commit.hash} &bull; {date}
                </p>
                <p>{commit.message}</p>
            </div>

            <ul className="w-full mt-2">
                {commit.changes !== null &&
                    commit.changes.map((change, changeIndex) => (
                        <li key={change.path} className="w-full flex gap-2 items-center">
                            <Checkbox
                                checked={checks[changeIndex]}
                                toggle={() => onCheck(commitIndex, changeIndex)}
                            />
                            <p className="">{change.status}</p>
                            <p>{change.path}</p>
                            {change.oldPath !== "" && <p>{change.oldPath}</p>}
                        </li>
                    ))}
            </ul>
        </li>
    )
}

export type ConfirmCommitsFormProps = {
    sessionId: string
    commits: Commit[]
}

export function ConfirmCommitsForm({ sessionId, commits }: ConfirmCommitsFormProps) {
    const defaultChecks: boolean[][] = []
    for (let i = 0; i < commits.length; i++) {
        defaultChecks.push(commits[i].changes.map(() => true))
    }

    const [checks, setChecks] = useState<boolean[][]>(defaultChecks)
    const [tokenCount, setTokenCount] = useState<number | null>(null)

    function handleCommitCheck(commitIndex: number, changeIndex: number) {
        setChecks((prev) => {
            const newChecks = [...prev]
            newChecks[commitIndex][changeIndex] = !newChecks[commitIndex][changeIndex]
            return newChecks
        })
    }

    async function handleSubmit(e: React.SubmitEvent<HTMLFormElement>) {
        e.preventDefault()

        const includedChanges: number[][] = []
        for (let i = 0; i < commits.length; i++) {
            includedChanges.push([])
            for (let j = 0; j < commits[i].changes.length; j++) {
                if (checks[i][j]) {
                    includedChanges[i].push(j)
                }
            }
        }

        const data: FormData = new FormData(e.target)
        const userPrompt = data.get("user-prompt")?.toString()
        const tokenCount = await apiGetTokenCount(sessionId, includedChanges, undefined, userPrompt)
        setTokenCount(tokenCount)
    }

    return (
        <Card open title="Confirm included diffs">
            <form
                className="w-full px-4 py-6"
                method="POST"
                action="/confirm-prompt"
                onSubmit={handleSubmit}
            >
                <ul className="w-full flex flex-col gap-4">
                    {commits.map((commit, commitIndex) => (
                        <Commit
                            key={commit.hash}
                            commit={commit}
                            checks={checks[commitIndex]}
                            commitIndex={commitIndex}
                            onCheck={handleCommitCheck}
                        />
                    ))}
                </ul>

                <div className="w-full mt-8 flex flex-col gap-1">
                    <label htmlFor="user-prompt" className="">
                        Specify the intentions of the post
                    </label>
                    <textarea
                        id="user-prompt"
                        name="user-prompt"
                        className="w-full min-h-20 rounded-lg border-3 border-black px-4 py-2"
                    ></textarea>
                </div>

                <button type="submit" className="btn blue w-fit mt-8 px-4 h-12">
                    Generate prompt
                </button>

                {tokenCount !== null && (
                    <div className="w-full mt-4 flex flex-col gap-1">
                        <p>Token count: {tokenCount}</p>
                        <a
                            href={`/result?session_id=${sessionId}`}
                            className="btn blue w-fit mt-8 px-4 h-12 flex items-center justify-center"
                        >
                            Proceed
                        </a>
                    </div>
                )}
            </form>
        </Card>
    )
}

export type ResultState =
    | {
          status: "generated"
          generatedOutput: string
      }
    | {
          status: "generating"
          eventsLocation: string
      }

export type ResultProps = {
    sessionId: string
    state: ResultState
}

export function Result({ sessionId, state }: ResultProps) {
    const [output, setOutput] = useState(state.status === "generated" ? state.generatedOutput : "")

    useEffect(() => {
        if (state.status !== "generating") {
            return
        }

        const events = new EventSource(`${API_URL}${state.eventsLocation}?session_id=${sessionId}`)

        events.addEventListener("update", (event) => {
            type Update = {
                text: string
            }
            const d = JSON.parse(event.data) as Update
            setOutput((prev) => prev + d.text)
        })

        events.addEventListener("close", () => {
            events.close()
        })

        return events.close
    }, [])

    return (
        <pre className="w-full text-wrap rounded-lg border-3 border-black p-4 bg-white shadow">
            {output}
        </pre>
    )
}

export const SESSION_STATUS_CLONED_REPO = 1
export const SESSION_STATUS_PROMPT_GENERATED = 2
export const SESSION_STATUS_GENERATING_RESULT = 3
export const SESSION_STATUS_RESULT_GENERATED = 4

export type SessionInfo = {
    session_id: string
    repo_owner: string
    repo_name: string
    created_at: string
    status: number
}

export type SessionLinkProps = {
    sessionId: string
    repoOwner: string
    repoName: string
    createdAt: string
    status: number
}

export function SessionLink({
    sessionId,
    repoOwner,
    repoName,
    createdAt,
    status,
}: SessionLinkProps) {
    let href: string = ""
    let statusStr: string
    switch (status) {
        case SESSION_STATUS_CLONED_REPO: {
            href = "/confirm-files?session_id=" + sessionId
            statusStr = "Confirm files"
            break
        }
        case SESSION_STATUS_PROMPT_GENERATED: {
            href = "/confirm-prompt?session_id=" + sessionId
            statusStr = "Confirm prompt"
            break
        }
        case SESSION_STATUS_RESULT_GENERATED: {
            statusStr = "In progress"
        }
        case SESSION_STATUS_GENERATING_RESULT: {
            href = `/result?session_id=${sessionId}`
            statusStr = "Generated"
            break
        }
        default: {
            throw new Error(`Invalid session status: ${status}`)
        }
    }

    const d = new Date(createdAt).toLocaleString("en-GB", {
        day: "2-digit",
        month: "2-digit",
        year: "numeric",
        hour: "2-digit",
        minute: "2-digit",
    })

    return (
        <a href={href} className="w-full h-16 px-4 flex flex-col justify-center hover:bg-blue-100">
            <span>
                {repoOwner}/{repoName}
            </span>
            <span className="text-sm text-gray-500">
                {statusStr} &bull; {d}
            </span>
        </a>
    )
}
