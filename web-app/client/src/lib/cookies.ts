import { type AstroCookies } from "astro"

export function validateSession(cookies: AstroCookies): boolean {
    if (!cookies.has("openai-api-key")) {
        return false
    }
    const session = cookies.get("openai-api-key")?.value
    if (session === null) {
        return false
    }
    const openAiApiKey = session?.toString() || null
    if (openAiApiKey === null) {
        return false
    }
    return true
}
