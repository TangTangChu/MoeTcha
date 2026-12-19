import { computed, reactive } from "vue";

import { ApiError, api, issuesOf } from "../api/client";
import type { ImageFile, InspectResult, Issue, Meta, PackData } from "../api/types";
import { notify, ui } from "./ui";

export function emptyMeta(): Meta {
    return {
        pack_name: "",
        author: "",
        version: "",
        description: "",
        tag_defs: {},
        tag_groups: {},
        grid: { size: 9, correct_min: 2, correct_max: 4, question: "请选出所有「{tag}」" },
        click: { question: "请点击图中{count}「{tag}」", count: 0 },
        grid_images: [],
        click_images: [],
    };
}

const HISTORY_LIMIT = 60;
const HISTORY_COALESCE_MS = 700;

export const pack = reactive({
    id: "",
    meta: emptyMeta(),
    files: [] as ImageFile[],
    issues: [] as Issue[],
    updatedAt: "",
    totalBytes: 0,
    dirty: false,
    loading: false,
    saving: false,
    lastSavedAt: "",
    inspect: null as InspectResult | null,
    past: [] as string[],
    future: [] as string[],
});

let lastLabel = "";
let lastPushAt = 0;

export const hasPack = computed(() => pack.id !== "");

export const gridFileIndex = computed(() => {
    const map = new Map<string, number>();
    pack.meta.grid_images.forEach((img, index) => map.set(img.file, index));
    return map;
});

export const clickFileIndex = computed(() => {
    const map = new Map<string, number>();
    pack.meta.click_images.forEach((img, index) => map.set(img.file, index));
    return map;
});

export const referencedFiles = computed(() => {
    const set = new Set<string>();
    for (const img of pack.meta.grid_images) set.add(img.file.toLowerCase());
    for (const img of pack.meta.click_images) set.add(img.file.toLowerCase());
    return set;
});

export const orphanFiles = computed(() => {
    return pack.files.filter((file) => !referencedFiles.value.has(file.name.toLowerCase()));
});

/** 包内已使用过的作品名，供「作品」输入做候选。 */
export const workOptions = computed(() =>
    collectNames((image) => (image.work ? [image.work] : []), [
        ...pack.meta.grid_images,
        ...pack.meta.click_images,
    ]),
);

/** 包内已标注过的角色名，供「角色」输入做候选。 */
export const characterOptions = computed(() =>
    collectNames((image) => (image.character ? [image.character] : []), pack.meta.grid_images),
);

type ImageEntry = Meta["grid_images"][number] | Meta["click_images"][number];

function collectNames<T extends ImageEntry>(pick: (image: T) => string[], images: T[]): string[] {
    const keys = new Set<string>();
    for (const image of images) {
        for (const name of pick(image)) {
            const trimmed = name.trim();
            if (trimmed) keys.add(trimmed);
        }
    }
    return [...keys].sort((a, b) => a.localeCompare(b, "zh-CN"));
}

function applyPackData(data: PackData): void {
    pack.id = data.id;
    pack.meta = data.meta;
    pack.files = data.files;
    pack.issues = data.issues;
    pack.updatedAt = data.updated_at;
    pack.totalBytes = data.total_bytes;
}

export async function openPack(id: string): Promise<boolean> {
    if (pack.id === id && !pack.loading) return true;
    pack.loading = true;
    try {
        const data = await api.getPack(id);
        applyPackData(data);
        pack.dirty = false;
        pack.past = [];
        pack.future = [];
        pack.inspect = null;
        pack.lastSavedAt = "";
        return true;
    } catch (err) {
        if (err instanceof ApiError && err.code === "UNAUTHORIZED") ui.tokenRequired = true;
        notify((err as Error).message);
        return false;
    } finally {
        pack.loading = false;
    }
}

export function closePack(): void {
    pack.id = "";
    pack.meta = emptyMeta();
    pack.files = [];
    pack.issues = [];
    pack.updatedAt = "";
    pack.totalBytes = 0;
    pack.dirty = false;
    pack.past = [];
    pack.future = [];
    pack.inspect = null;
    pack.lastSavedAt = "";
}

/** 修改 meta 的统一入口：记录撤销快照并标记未保存。 */
export function mutate(fn: (meta: Meta) => void, label = ""): void {
    snapshot(label);
    fn(pack.meta);
    pack.dirty = true;
}

/** 直接改动响应式对象前调用，记录一份撤销快照。 */
export function snapshot(label = ""): void {
    const now = Date.now();
    const coalesce = label !== "" && label === lastLabel && now - lastPushAt < HISTORY_COALESCE_MS;
    if (coalesce) return;
    pack.past.push(JSON.stringify(pack.meta));
    if (pack.past.length > HISTORY_LIMIT) pack.past.shift();
    pack.future.length = 0;
    lastLabel = label;
    lastPushAt = now;
}

export function undo(): void {
    const snapshot = pack.past.pop();
    if (!snapshot) return;
    pack.future.push(JSON.stringify(pack.meta));
    pack.meta = JSON.parse(snapshot) as Meta;
    pack.dirty = true;
    notify("已撤销");
}

export function redo(): void {
    const snapshot = pack.future.pop();
    if (!snapshot) return;
    pack.past.push(JSON.stringify(pack.meta));
    pack.meta = JSON.parse(snapshot) as Meta;
    pack.dirty = true;
    notify("已重做");
}

export const canUndo = computed(() => pack.past.length > 0);
export const canRedo = computed(() => pack.future.length > 0);

export async function savePack(): Promise<boolean> {
    if (!pack.id || pack.saving) return false;
    pack.saving = true;
    ui.busy = true;
    try {
        const data = await api.saveMeta(pack.id, pack.meta);
        applyPackData(data);
        pack.dirty = false;
        pack.past = [];
        pack.future = [];
        pack.lastSavedAt = new Date().toLocaleTimeString("zh-CN", { hour12: false });
        notify(`已保存 ${pack.lastSavedAt}（线上服务需 reload 后生效）`);
        return true;
    } catch (err) {
        const issues = issuesOf(err);
        if (issues.length > 0) {
            pack.issues = issues;
            ui.validationOpen = true;
            notify(`无法保存：${issues[0].message}${issues.length > 1 ? `（共 ${issues.length} 个问题）` : ""}`);
        } else {
            if (err instanceof ApiError && err.code === "UNAUTHORIZED") ui.tokenRequired = true;
            notify((err as Error).message);
        }
        return false;
    } finally {
        pack.saving = false;
        ui.busy = false;
    }
}

export async function reloadPack(): Promise<void> {
    if (!pack.id) return;
    const hadDirty = pack.dirty;
    pack.loading = true;
    try {
        const data = await api.getPack(pack.id);
        applyPackData(data);
        if (hadDirty) {
            // 重新加载会丢弃未保存修改。
            notify("已从磁盘重新加载，未保存的修改已丢弃");
        }
        pack.dirty = false;
        pack.past = [];
        pack.future = [];
    } catch (err) {
        notify((err as Error).message);
    } finally {
        pack.loading = false;
    }
}

export async function inspectNow(): Promise<InspectResult | null> {
    if (!pack.id) return null;
    try {
        pack.inspect = await api.inspectPack(pack.id);
        return pack.inspect;
    } catch (err) {
        notify((err as Error).message);
        return null;
    }
}

export async function validateNow(): Promise<Issue[]> {
    if (!pack.id) return [];
    try {
        const result = await api.validatePack(pack.id);
        pack.issues = result.issues;
        return result.issues;
    } catch (err) {
        notify((err as Error).message);
        return [];
    }
}

export function upsertFile(file: ImageFile): void {
    const index = pack.files.findIndex((item) => item.name === file.name);
    if (index >= 0) pack.files[index] = file;
    else pack.files.push(file);
    pack.files.sort((a, b) => a.name.localeCompare(b.name, "zh-CN"));
}

export function removeFile(name: string): void {
    pack.files = pack.files.filter((item) => item.name !== name);
}
