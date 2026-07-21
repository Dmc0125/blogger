import { API_URL } from "@/config"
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
                className={
                    "w-full py-4 px-4 bg-blue-100 " +
                    (open
                        ? "rounded-t-[calc(var(--radius-lg)-3px)]"
                        : "rounded-[calc(var(--radius-lg)-3px)]")
                }
            >
                <h1 className="w-fit text-2xl font-semibold">{title}</h1>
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

export type RepositoryFormProps = {
    open?: boolean
    repoOwner?: string
    repoName?: string
}

export function RepositoryForm({
    open = true,
    repoOwner = "",
    repoName = "",
}: RepositoryFormProps) {
    return (
        <Card open={open} title="Select a repository">
            <form
                className="w-full flex flex-col gap-8 px-4 py-6"
                method="POST"
                action="/confirm-files"
            >
                <div className="w-full flex flex-col gap-1">
                    <label htmlFor="github-repo-owner" className="label">
                        GitHub repo owner
                    </label>
                    <input
                        type="text"
                        id="github-repo-owner"
                        name="github-repo-owner"
                        placeholder="Enter GitHub repo owner"
                        className="input"
                        defaultValue={repoOwner}
                    />
                </div>

                <div className="w-full flex flex-col gap-1">
                    <label htmlFor="github-repo-owner" className="label">
                        GitHub repo name
                    </label>
                    <input
                        type="text"
                        id="github-repo-name"
                        name="github-repo-name"
                        placeholder="Enter GitHub repo name"
                        className="input"
                        defaultValue={repoName}
                    />
                </div>

                <button type="submit" className="btn blue w-fit px-4 h-12">
                    Generate
                </button>
            </form>
        </Card>
    )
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

type FileLineProps = {
    toggleIgnored: () => void
} & File

function FileLine({ name, size, ignored, toggleIgnored }: FileLineProps) {
    let nameShort = name
    if (name.length > 15) {
        nameShort = name.substring(0, 15) + "..."
    }

    return (
        <li className="w-full grid grid-cols-subgrid col-span-full items-center not-last:mb-2">
            <div
                className={
                    "relative size-5 justify-self-center flex items-center justify-center " +
                    "border-3 border-black text-white rounded-md " +
                    (ignored ? "bg-white" : "bg-blue-500")
                }
            >
                {!ignored && (
                    <svg
                        xmlns="http://www.w3.org/2000/svg"
                        fill="none"
                        viewBox="0 0 24 24"
                        strokeWidth="4"
                        stroke="currentColor"
                        className="size-3 aboslute"
                    >
                        <path
                            strokeLinecap="round"
                            strokeLinejoin="round"
                            d="m4.5 12.75 6 6 9-13.5"
                        />
                    </svg>
                )}

                <input
                    type="checkbox"
                    className="absolute -inset-2 opacity-0 cursor-pointer"
                    checked={!ignored}
                    onChange={toggleIgnored}
                />
            </div>
            <p>{nameShort}</p>
            <p>{formatBytes(size)}</p>
        </li>
    )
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

    function toggleIgnored(index: number) {
        setFiles((files) => {
            const newFiles = [...files]
            newFiles[index].ignored = !newFiles[index].ignored
            return newFiles
        })
    }

    function onSubmit(e: React.SubmitEvent<HTMLFormElement>) {
        e.preventDefault()

        const form = e.target as HTMLFormElement
        if (!(form instanceof HTMLFormElement)) {
            throw new Error("Expected form element")
        }

        const includedFiles: string[] = []
        for (const file of files) {
            if (!file.ignored) {
                includedFiles.push(file.fullpath)
            }
        }

        const inp = document.createElement("input")
        inp.type = "hidden"
        inp.name = "included-files"
        inp.value = includedFiles.join(",")
        form.appendChild(inp)

        form.submit()
    }

    return (
        <Card open={open} title="Confirm included files">
            <form
                className="w-full px-4 py-6"
                method="POST"
                action="/confirm-prompt"
                onSubmit={onSubmit}
            >
                <input type="hidden" name="session_id" value={sessionId} />

                <ul className="w-full grid grid-cols-[auto_1fr_auto] gap-x-4">
                    <li className="w-full grid grid-cols-subgrid col-span-full font-semibold text-md text-black">
                        <p>Included</p>
                        <p>Name</p>
                        <p>Size</p>
                    </li>

                    <div className="w-full col-span-full h-[3px] bg-black mt-2 mb-4"></div>

                    {files.map((file, i) => (
                        <FileLine
                            key={file.fullpath}
                            name={file.name}
                            fullpath={file.fullpath}
                            ignored={file.ignored}
                            size={file.size}
                            toggleIgnored={() => toggleIgnored(i)}
                        />
                    ))}
                </ul>

                <button type="submit" className="btn blue w-fit mt-8 px-4 h-12">
                    Generate prompt
                </button>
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
