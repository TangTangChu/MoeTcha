import { onBeforeUnmount, onMounted } from "vue";

export interface HotkeyHandler {
    /** 形如 "mod+s"、"mod+shift+z"、"delete"、"escape"。 */
    keys: string;
    handler: (event: KeyboardEvent) => void;
    /** 允许在输入框内触发；默认只在非输入区域响应。 */
    allowInInput?: boolean;
}

function isEditable(target: EventTarget | null): boolean {
    const el = target as HTMLElement | null;
    if (!el) return false;
    const tag = el.tagName;
    return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable;
}

function describe(event: KeyboardEvent): string {
    const parts: string[] = [];
    if (event.ctrlKey || event.metaKey) parts.push("mod");
    if (event.shiftKey) parts.push("shift");
    if (event.altKey) parts.push("alt");
    parts.push(event.key.toLowerCase());
    return parts.join("+");
}

/** 全局快捷键：统一在窗口层监听，输入框内默认不响应普通按键。 */
export function useHotkeys(handlers: HotkeyHandler[]): void {
    const onKeyDown = (event: KeyboardEvent): void => {
        const combo = describe(event);
        for (const item of handlers) {
            if (item.keys !== combo) continue;
            if (!item.allowInInput && isEditable(event.target)) continue;
            event.preventDefault();
            item.handler(event);
            return;
        }
    };

    onMounted(() => window.addEventListener("keydown", onKeyDown));
    onBeforeUnmount(() => window.removeEventListener("keydown", onKeyDown));
}
