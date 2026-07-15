import { useEffect, useState } from "react"
import { API_URL } from "../config"

export type File = {
    name: string
    fullpath: string
    ignored: boolean
}

export type ValidateRepoProps = {
    sessionId: string
    repoOwner: string
    repoName: string
    files: File[]
}

export function ValidateRepo({
    sessionId,
    repoOwner,
    repoName,
    files: filesProp,
}: ValidateRepoProps) {
    const [files, setFiles] = useState<File[]>(filesProp)
    const [submitting, setSubmitting] = useState(false)
    const [tokenCount, setTokenCount] = useState<number | null>(null)
    const [openaiApiKey, setOpenaiApiKey] = useState<string>("")

    useEffect(() => {
        setFiles(filesProp)

        // load openai api key from local storage
        const lsOpenaiApiKey = localStorage.getItem("openai-api-key")
        if (lsOpenaiApiKey === null || lsOpenaiApiKey === "") {
            window.location.replace("/")
        } else {
            setOpenaiApiKey(lsOpenaiApiKey)
        }
    }, [])

    function toggleFile(idx: number) {
        const newFiles = [...files]
        newFiles[idx].ignored = !newFiles[idx].ignored
        setFiles(newFiles)
    }

    async function handleSubmit() {
        setSubmitting(true)

        const data = JSON.stringify({ files })
        const res = await fetch(`${API_URL}/generate-prompt`, {
            method: "POST",
            headers: {
                "session-id": sessionId,
                "OpenAI-Api-Key": openaiApiKey,
                "Content-Type": "application/json",
            },
            body: data,
        })
        if (!res.ok) {
            console.log(res.status, await res.text())
            return
        }
        const tokenCountResponse: string = await res.json()
        setTokenCount(Number(tokenCountResponse))

        setSubmitting(false)
    }

    return (
        <>
            <ul className="mt-10 flex flex-col gap-2">
                {files.map((file, idx) => (
                    <li
                        key={file.fullpath}
                        className={file.ignored ? "text-gray-700" : ""}
                        onClick={() => toggleFile(idx)}
                    >
                        {file.fullpath}
                    </li>
                ))}
            </ul>

            {tokenCount !== null ? (
                <>
                    <div className="mt-10 text-center">
                        <p className="text-2xl font-semibold">Token count: {tokenCount}</p>
                    </div>
                    <button
                        type="button"
                        className="mt-10 bg-blue-500 hover:bg-blue-700 text-white font-bold py-2 px-4 rounded"
                    >
                        Generate readme
                    </button>
                </>
            ) : (
                <button
                    type="button"
                    disabled={submitting}
                    className="mt-10 bg-blue-500 hover:bg-blue-700 text-white font-bold py-2 px-4 rounded"
                    onClick={handleSubmit}
                >
                    Generate prompt
                </button>
            )}
        </>
    )
}
