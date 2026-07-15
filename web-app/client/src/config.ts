type ImportMetaEnv = {
    MODE: "development" | "production"
    SITE: string
}

type ImportMeta = {
    env: ImportMetaEnv
}

const env = (import.meta as any as ImportMeta).env as any as ImportMetaEnv

export const API_URL = env.MODE === "development" ? "http://localhost:8080/api" : env.SITE + "/api"
