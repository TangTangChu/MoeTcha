import type {
    GridGenerateRequest,
    GridGenerateResult,
    ImageFile,
    InspectResult,
    Issue,
    Meta,
    Overview,
    PackData,
    PackSummary,
    PreviewRequest,
    PreviewResult,
    ValidateResult,
} from "./types";

const TOKEN_STORAGE_KEY = "moetcha-editor-token";

export class ApiError extends Error {
    readonly status: number;
    readonly code: string;
    readonly details?: unknown;

    constructor(status: number, code: string, message: string, details?: unknown) {
        super(message);
        this.name = "ApiError";
        this.status = status;
        this.code = code;
        this.details = details;
    }
}

export function getToken(): string {
    try {
        return window.sessionStorage.getItem(TOKEN_STORAGE_KEY) ?? "";
    } catch {
        return "";
    }
}

export function setToken(token: string): void {
    try {
        if (token) window.sessionStorage.setItem(TOKEN_STORAGE_KEY, token);
        else window.sessionStorage.removeItem(TOKEN_STORAGE_KEY);
    } catch {
        // sessionStorage 不可用时令牌只保存在内存。
    }
}

interface Envelope<T> {
    ok: boolean;
    data?: T;
    error?: { code: string; message: string; details?: unknown };
    request_id?: string;
    timestamp?: string;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers);
    const token = getToken();
    if (token) headers.set("X-Editor-Token", token);
    if (init.body !== undefined && !(init.body instanceof FormData)) {
        headers.set("Content-Type", "application/json");
    }

    let response: Response;
    try {
        response = await fetch(path, { ...init, headers });
    } catch (err) {
        throw new ApiError(0, "NETWORK", `无法连接编辑器服务：${(err as Error).message}`);
    }

    const text = await response.text();
    let envelope: Envelope<T> | null = null;
    if (text) {
        try {
            envelope = JSON.parse(text) as Envelope<T>;
        } catch {
            envelope = null;
        }
    }

    if (!envelope) {
        throw new ApiError(response.status, "BAD_RESPONSE", `响应不是合法 JSON（HTTP ${response.status}）`);
    }
    if (!envelope.ok) {
        const code = envelope.error?.code ?? "UNKNOWN";
        const message = envelope.error?.message ?? `请求失败（HTTP ${response.status}）`;
        if (response.status === 401) {
            // 401 统一交给外壳打开令牌闸门。
            window.dispatchEvent(new CustomEvent("editor:unauthorized"));
        }
        throw new ApiError(response.status, code, message, envelope.error?.details);
    }
    return envelope.data as T;
}

function packPath(id: string, suffix: string): string {
    return `/api/packs/${encodeURIComponent(id)}${suffix}`;
}

export const api = {
    overview(): Promise<Overview> {
        return request<Overview>("/api/overview");
    },

    listPacks(): Promise<PackSummary[]> {
        return request<{ packs: PackSummary[] }>("/api/packs").then((data) => data.packs);
    },

    createPack(id: string): Promise<PackData> {
        return request<PackData>("/api/packs", { method: "POST", body: JSON.stringify({ id }) });
    },

    deletePack(id: string): Promise<void> {
        return request<unknown>(packPath(id, ""), { method: "DELETE" }).then(() => undefined);
    },

    getPack(id: string): Promise<PackData> {
        return request<PackData>(packPath(id, ""));
    },

    saveMeta(id: string, meta: Meta): Promise<PackData> {
        return request<PackData>(packPath(id, "/meta"), { method: "PUT", body: JSON.stringify(meta) });
    },

    validatePack(id: string): Promise<ValidateResult> {
        return request<ValidateResult>(packPath(id, "/validate"), { method: "POST", body: "{}" });
    },

    inspectPack(id: string): Promise<InspectResult> {
        return request<InspectResult>(packPath(id, "/inspect"), { method: "POST", body: "{}" });
    },

    preview(id: string, options: PreviewRequest): Promise<PreviewResult> {
        return request<PreviewResult>(packPath(id, "/preview"), {
            method: "POST",
            body: JSON.stringify(options),
        });
    },
    compose(id: string, body: GridGenerateRequest): Promise<GridGenerateResult> {
        return request<GridGenerateResult>(packPath(id, "/compose"), {
            method: "POST",
            body: JSON.stringify(body),
        });
    },

    cropState(id: string, name: string): Promise<{ rect: { x: number; y: number; size: number } | null }> {
        return request<{ rect: { x: number; y: number; size: number } | null }>(
            packPath(id, `/crop?name=${encodeURIComponent(name)}`),
        );
    },

    async uploadImage(id: string, file: File): Promise<ImageFile> {
        const form = new FormData();
        form.append("file", file, file.name);
        return request<ImageFile>(packPath(id, "/images"), { method: "POST", body: form });
    },

    crop(
        id: string,
        body: { source: string; name: string; x: number; y: number; size: number; quality?: number },
    ): Promise<ImageFile> {
        return request<ImageFile>(packPath(id, "/crop"), { method: "POST", body: JSON.stringify(body) });
    },

    resetCrop(id: string, name: string): Promise<ImageFile> {
        return request<ImageFile>(packPath(id, "/crop/reset"), {
            method: "POST",
            body: JSON.stringify({ name }),
        });
    },

    async deleteFile(id: string, name: string): Promise<void> {
        await request<unknown>(packPath(id, `/file?name=${encodeURIComponent(name)}`), { method: "DELETE" });
    },

    fileUrl(id: string, name: string, width?: number, version?: string): string {
        const params = new URLSearchParams({ name });
        if (width) params.set("w", String(width));
        if (version) params.set("v", version);
        return packPath(id, `/file?${params.toString()}`);
    },

    originalUrl(id: string, name: string): string {
        return packPath(id, `/original?name=${encodeURIComponent(name)}`);
    },

    previewAssetUrl(assetKey: string): string {
        return `/api/preview/asset/${encodeURIComponent(assetKey)}`;
    },
};

/** 取出错误响应里附带的问题列表；没有时返回空数组。 */
export function issuesOf(err: unknown): Issue[] {
    if (err instanceof ApiError && Array.isArray(err.details)) {
        return err.details as Issue[];
    }
    return [];
}
