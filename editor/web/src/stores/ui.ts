import { reactive } from "vue";

export type ThemeMode = "light" | "dark";

export type DiscardChoice = "save" | "discard" | "cancel";

interface DiscardPrompt {
    title: string;
    message: string;
    resolve: (choice: DiscardChoice) => void;
}

interface ConfirmPrompt {
    title: string;
    message: string;
    confirmText: string;
    cancelText: string;
    danger: boolean;
    resolve: (ok: boolean) => void;
}

const THEME_KEY = "moetcha-editor-theme";

export const ui = reactive({
    theme: "light" as ThemeMode,
    status: "就绪",
    busy: false,
    tokenRequired: false,
    tokenGate: false,
    tokenInput: "",
    tokenError: "",
    discard: null as DiscardPrompt | null,
    confirm: null as ConfirmPrompt | null,
    validationOpen: false,
    previewOpen: false,
    inspectOpen: false,
});

/** 打开令牌输入闸门。 */
export function requireToken(): void {
    ui.tokenGate = true;
    ui.tokenError = "";
}

export function closeTokenGate(): void {
    ui.tokenGate = false;
    ui.tokenInput = "";
    ui.tokenError = "";
}

export function initTheme(): void {
    let stored: string | null = null;
    try {
        stored = window.localStorage.getItem(THEME_KEY);
    } catch {
        stored = null;
    }
    if (stored === "light" || stored === "dark") {
        ui.theme = stored;
    } else {
        ui.theme = window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
    }
    applyTheme();
}

export function setTheme(mode: ThemeMode): void {
    ui.theme = mode;
    applyTheme();
    try {
        window.localStorage.setItem(THEME_KEY, mode);
    } catch {
        // 隐私模式下写不进去，仅当次生效。
    }
}

export function toggleTheme(): void {
    setTheme(ui.theme === "dark" ? "light" : "dark");
}

function applyTheme(): void {
    document.documentElement.classList.toggle("dark", ui.theme === "dark");
}

export function notify(message: string): void {
    ui.status = message;
}

export function askDiscard(title: string, message: string): Promise<DiscardChoice> {
    return new Promise((resolve) => {
        ui.discard = { title, message, resolve };
    });
}

export function resolveDiscard(choice: DiscardChoice): void {
    const prompt = ui.discard;
    ui.discard = null;
    prompt?.resolve(choice);
}

export function askConfirm(options: {
    title: string;
    message: string;
    confirmText?: string;
    cancelText?: string;
    danger?: boolean;
}): Promise<boolean> {
    return new Promise((resolve) => {
        ui.confirm = {
            title: options.title,
            message: options.message,
            confirmText: options.confirmText ?? "确定",
            cancelText: options.cancelText ?? "取消",
            danger: options.danger ?? false,
            resolve,
        };
    });
}

export function resolveConfirm(ok: boolean): void {
    const prompt = ui.confirm;
    ui.confirm = null;
    prompt?.resolve(ok);
}
