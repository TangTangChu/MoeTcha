<script setup lang="ts">
import { AnriButton } from "anri-ui";
import {
    ArrowDownTrayIcon,
    MagnifyingGlassMinusIcon,
    MagnifyingGlassPlusIcon,
    TrashIcon,
} from "@heroicons/vue/24/outline";
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { useRoute } from "vue-router";

import { api } from "../api/client";
import type { Region } from "../api/types";
import IconButton from "../components/IconButton.vue";
import TagChipsInput from "../components/TagChipsInput.vue";
import { useHotkeys } from "../composables/useHotkeys";
import { useTagIndex } from "../composables/useTagIndex";
import { mutate, openPack, pack, savePack, snapshot, upsertFile, workOptions } from "../stores/pack";
import { askConfirm, notify, ui } from "../stores/ui";

const props = defineProps<{ id: string }>();
const route = useRoute();
const index = useTagIndex(() => pack.meta);

const selectedFile = ref("");
const zoom = ref(1);
const autoFit = ref(true);
const canvas = ref<HTMLElement | null>(null);
const content = ref<HTMLElement | null>(null);
const containerWidth = ref(0);
const containerHeight = ref(0);
const natural = reactive({ width: 0, height: 0 });
const dragOver = ref(false);
const fileInput = ref<HTMLInputElement | null>(null);
const selectedRegion = ref<number>(-1);
const activeTag = ref<string>("");
const preview = ref<{ x: number; y: number; w: number; h: number } | null>(null);

type Mode = "none" | "draw" | "move" | "nw" | "ne" | "sw" | "se";
const drag = reactive({
    mode: "none" as Mode,
    startX: 0,
    startY: 0,
    x: 0,
    y: 0,
    w: 0,
    h: 0,
});

let observer: ResizeObserver | null = null;

const selectedImage = computed(() => pack.meta.click_images.find((image) => image.file === selectedFile.value) ?? null);
const regions = computed<Region[]>(() => selectedImage.value?.regions ?? []);

const fileVersion = computed(() => {
    const map = new Map<string, string>();
    for (const file of pack.files) map.set(file.name, String(new Date(file.updated_at).getTime()));
    return map;
});

/** 按首次出现顺序给标签分配区域色板颜色。 */
const tagOrder = computed(() => {
    const order: string[] = [];
    for (const region of regions.value) {
        const tag = region.tag.trim();
        if (!order.includes(tag)) order.push(tag);
    }
    return order;
});

function colorOf(tag: string): string {
    const indexOf = tagOrder.value.indexOf(tag.trim());
    const slot = ((indexOf >= 0 ? indexOf : 0) % 8) + 1;
    return `var(--region-${slot})`;
}

const groups = computed(() => {
    const map = new Map<string, { region: Region; index: number }[]>();
    regions.value.forEach((region, regionIndex) => {
        const tag = region.tag.trim();
        const list = map.get(tag) ?? [];
        list.push({ region, index: regionIndex });
        map.set(tag, list);
    });
    return [...map.entries()].map(([tag, rows]) => ({
        tag,
        color: colorOf(tag),
        rows,
    }));
});

const scale = computed(() => (natural.width > 0 ? (containerWidth.value * zoom.value) / natural.width : 0));
const contentWidth = computed(() => (containerWidth.value > 0 ? containerWidth.value * zoom.value : 0));
const contentHeight = computed(() => (natural.width > 0 ? contentWidth.value * (natural.height / natural.width) : 0));

// fitZoom 让整幅图同时落在容器的宽高之内（相对以宽度为基准的 100%）。
const fitZoom = computed(() => {
    if (!natural.width || !natural.height || !containerWidth.value || !containerHeight.value) return 1;
    const byHeight = (containerHeight.value * natural.width) / (containerWidth.value * natural.height);
    return Math.min(1, byHeight);
});

function clampZoom(value: number): number {
    return Math.min(4, Math.max(0.1, Math.round(value * 100) / 100));
}

function applyFit(): void {
    if (autoFit.value) zoom.value = clampZoom(fitZoom.value);
}

onMounted(async () => {
    if (pack.id !== props.id) await openPack(props.id);
    const file = route.query.file;
    const initial =
        typeof file === "string" && pack.meta.click_images.some((image) => image.file === file)
            ? file
            : (pack.meta.click_images[0]?.file ?? "");
    selectImage(initial);
    if (typeof file === "string" && file) {
        await nextTick();
        canvas.value?.scrollIntoView({ block: "center", behavior: "smooth" });
    }
});

watch(
    () => route.query.file,
    async (file) => {
        if (typeof file !== "string" || !file) return;
        if (!pack.meta.click_images.some((image) => image.file === file)) return;
        selectImage(file);
        await nextTick();
        canvas.value?.scrollIntoView({ block: "center", behavior: "smooth" });
    },
);

// 画布随选中图片挂载，元素出现后再绑定尺寸观察。
watch(
    [canvas, selectedFile],
    () => {
        observer?.disconnect();
        observer = null;
        const el = canvas.value;
        if (!el) return;
        containerWidth.value = el.clientWidth;
        containerHeight.value = el.clientHeight;
        observer = new ResizeObserver(() => {
            if (!canvas.value) return;
            containerWidth.value = canvas.value.clientWidth;
            containerHeight.value = canvas.value.clientHeight;
            applyFit();
        });
        observer.observe(el);
    },
    { flush: "post" },
);

function selectImage(file: string): void {
    selectedFile.value = file;
    selectedRegion.value = -1;
    activeTag.value = "";
    autoFit.value = true;
    zoom.value = 1;
    natural.width = 0;
    natural.height = 0;
    preview.value = null;
}

function onImageLoad(event: Event): void {
    const img = event.target as HTMLImageElement;
    natural.width = img.naturalWidth;
    natural.height = img.naturalHeight;
    applyFit();
}

function description(region: Region): string {
    return `${region.x}, ${region.y} · ${region.width}×${region.height}`;
}

function describe(key: string): string {
    const usage = index.map.value.get(key);
    if (!usage) return "";
    const parts: string[] = [];
    if (usage.gridCount) parts.push(`${usage.gridCount} 图`);
    if (usage.clickCount) parts.push(`${usage.clickCount} 区域`);
    return parts.join(" · ");
}

function toImage(event: PointerEvent): { x: number; y: number } {
    const el = content.value;
    if (!el || scale.value <= 0) return { x: 0, y: 0 };
    const rect = el.getBoundingClientRect();
    return {
        x: (event.clientX - rect.left) / scale.value,
        y: (event.clientY - rect.top) / scale.value,
    };
}

function hitHandle(region: Region, point: { x: number; y: number }): Mode {
    const threshold = 10 / Math.max(scale.value, 0.0001);
    const corners: [Mode, number, number][] = [
        ["nw", region.x, region.y],
        ["ne", region.x + region.width, region.y],
        ["sw", region.x, region.y + region.height],
        ["se", region.x + region.width, region.y + region.height],
    ];
    for (const [mode, cx, cy] of corners) {
        if (Math.abs(point.x - cx) <= threshold && Math.abs(point.y - cy) <= threshold) return mode;
    }
    return "none";
}

function regionAt(point: { x: number; y: number }): number {
    for (let i = regions.value.length - 1; i >= 0; i -= 1) {
        const region = regions.value[i];
        if (
            point.x >= region.x &&
            point.x <= region.x + region.width &&
            point.y >= region.y &&
            point.y <= region.y + region.height
        ) {
            return i;
        }
    }
    return -1;
}

function onPointerDown(event: PointerEvent): void {
    if (!selectedImage.value || scale.value <= 0) return;
    const point = toImage(event);
    const el = content.value;
    if (!el) return;

    if (selectedRegion.value >= 0) {
        const region = regions.value[selectedRegion.value];
        if (region) {
            const handle = hitHandle(region, point);
            if (handle !== "none") {
                beginDrag(event, handle, region);
                return;
            }
        }
    }

    const hit = regionAt(point);
    if (hit >= 0) {
        selectedRegion.value = hit;
        const region = regions.value[hit];
        beginDrag(event, "move", region);
        return;
    }

    selectedRegion.value = -1;
    drag.mode = "draw";
    drag.startX = point.x;
    drag.startY = point.y;
    preview.value = { x: point.x, y: point.y, w: 0, h: 0 };
    el.setPointerCapture(event.pointerId);
    event.preventDefault();
}

function beginDrag(event: PointerEvent, mode: Mode, region: Region): void {
    const el = content.value;
    if (!el) return;
    snapshot(`region:${mode}`);
    drag.mode = mode;
    drag.startX = toImage(event).x;
    drag.startY = toImage(event).y;
    drag.x = region.x;
    drag.y = region.y;
    drag.w = region.width;
    drag.h = region.height;
    el.setPointerCapture(event.pointerId);
    event.preventDefault();
}

function onPointerMove(event: PointerEvent): void {
    if (!selectedImage.value || scale.value <= 0) return;
    const point = toImage(event);

    if (drag.mode === "none") {
        const el = content.value;
        if (!el) return;
        if (selectedRegion.value >= 0) {
            const region = regions.value[selectedRegion.value];
            const handle = region ? hitHandle(region, point) : "none";
            el.style.cursor =
                handle === "move"
                    ? "grab"
                    : handle === "nw" || handle === "se"
                      ? "nwse-resize"
                      : handle === "ne" || handle === "sw"
                        ? "nesw-resize"
                        : "crosshair";
        } else {
            el.style.cursor = "crosshair";
        }
        return;
    }

    if (drag.mode === "draw") {
        preview.value = {
            x: Math.round(Math.min(drag.startX, point.x)),
            y: Math.round(Math.min(drag.startY, point.y)),
            w: Math.round(Math.abs(point.x - drag.startX)),
            h: Math.round(Math.abs(point.y - drag.startY)),
        };
        return;
    }

    if (drag.mode === "move") {
        const indexOf = selectedRegion.value;
        const region = regions.value[indexOf];
        if (!region) return;
        const dx = point.x - drag.startX;
        const dy = point.y - drag.startY;
        region.x = Math.min(natural.width - region.width, Math.max(0, Math.round(drag.x + dx)));
        region.y = Math.min(natural.height - region.height, Math.max(0, Math.round(drag.y + dy)));
        return;
    }

    const indexOf = selectedRegion.value;
    const region = regions.value[indexOf];
    if (!region) return;
    const startLeft = drag.x;
    const startTop = drag.y;
    const startRight = drag.x + drag.w;
    const startBottom = drag.y + drag.h;
    const dx = point.x - drag.startX;
    const dy = point.y - drag.startY;
    const minSize = 6;
    let left = startLeft;
    let top = startTop;
    let width = drag.w;
    let height = drag.h;

    if (drag.mode === "se") {
        width = Math.max(minSize, Math.min(natural.width - startLeft, drag.w + dx));
        height = Math.max(minSize, Math.min(natural.height - startTop, drag.h + dy));
    } else if (drag.mode === "ne") {
        width = Math.max(minSize, Math.min(natural.width - startLeft, drag.w + dx));
        height = Math.max(minSize, Math.min(startBottom, drag.h - dy));
        top = startBottom - height;
    } else if (drag.mode === "sw") {
        width = Math.max(minSize, Math.min(startRight, drag.w - dx));
        height = Math.max(minSize, Math.min(natural.height - startTop, drag.h + dy));
        left = startRight - width;
    } else {
        width = Math.max(minSize, Math.min(startRight, drag.w - dx));
        height = Math.max(minSize, Math.min(startBottom, drag.h - dy));
        left = startRight - width;
        top = startBottom - height;
    }

    region.x = Math.round(left);
    region.y = Math.round(top);
    region.width = Math.round(width);
    region.height = Math.round(height);
}

function onPointerUp(event: PointerEvent): void {
    const mode = drag.mode;
    drag.mode = "none";
    content.value?.releasePointerCapture(event.pointerId);

    if (mode === "draw") {
        const box = preview.value;
        preview.value = null;
        if (!box || box.w < 6 || box.h < 6 || !selectedImage.value) return;
        const x = Math.min(Math.max(box.x, 0), Math.max(0, natural.width - box.w));
        const y = Math.min(Math.max(box.y, 0), Math.max(0, natural.height - box.h));
        const width = Math.min(box.w, natural.width - x);
        const height = Math.min(box.h, natural.height - y);
        const file = selectedFile.value;
        const tag = activeTag.value;
        const newIndex = regions.value.length;
        mutate((meta) => {
            const image = meta.click_images.find((item) => item.file === file);
            if (!image) return;
            image.regions.push({ tag, x, y, width, height });
        });
        selectedRegion.value = newIndex;
        return;
    }

    if (mode !== "none") pack.dirty = true;
}

function setRegionTag(indexOf: number, value: string[]): void {
    const file = selectedFile.value;
    const tag = value[0] ?? "";
    mutate((meta) => {
        const image = meta.click_images.find((item) => item.file === file);
        if (!image) return;
        const region = image.regions[indexOf];
        if (region) region.tag = tag;
    });
}

function setSelectedWork(value: string[]): void {
    const file = selectedFile.value;
    const work = value[0] ?? "";
    mutate((meta) => {
        const image = meta.click_images.find((item) => item.file === file);
        if (image) image.work = work;
    });
}

function setActiveTag(tag: string): void {
    activeTag.value = activeTag.value === tag ? "" : tag;
}

function deleteRegion(indexOf: number): void {
    const file = selectedFile.value;
    mutate((meta) => {
        const image = meta.click_images.find((item) => item.file === file);
        if (!image) return;
        image.regions.splice(indexOf, 1);
    });
    selectedRegion.value = -1;
}

function deleteGroup(tag: string): void {
    const file = selectedFile.value;
    mutate((meta) => {
        const image = meta.click_images.find((item) => item.file === file);
        if (!image) return;
        image.regions = image.regions.filter((region) => region.tag.trim() !== tag);
    });
    if (activeTag.value === tag) activeTag.value = "";
    selectedRegion.value = -1;
}

async function clearAll(): Promise<void> {
    if (regions.value.length === 0) return;
    const ok = await askConfirm({
        title: "清空全部区域",
        message: `将清空「${selectedFile.value}」上的 ${regions.value.length} 个区域。`,
        confirmText: "清除",
        danger: true,
    });
    if (!ok) return;
    const file = selectedFile.value;
    mutate((meta) => {
        const image = meta.click_images.find((item) => item.file === file);
        if (image) image.regions = [];
    });
    selectedRegion.value = -1;
}

function duplicateSelected(): void {
    const indexOf = selectedRegion.value;
    const file = selectedFile.value;
    const region = regions.value[indexOf];
    if (!region) return;
    const copy = {
        ...region,
        x: Math.min(region.x + 10, natural.width - region.width),
        y: Math.min(region.y + 10, natural.height - region.height),
    };
    mutate((meta) => {
        const image = meta.click_images.find((item) => item.file === file);
        if (!image) return;
        image.regions.splice(indexOf + 1, 0, copy);
    });
    selectedRegion.value = indexOf + 1;
}

function nudge(dx: number, dy: number): void {
    const region = regions.value[selectedRegion.value];
    if (!region) return;
    region.x = Math.min(natural.width - region.width, Math.max(0, region.x + dx));
    region.y = Math.min(natural.height - region.height, Math.max(0, region.y + dy));
    pack.dirty = true;
}

function setZoom(next: number): void {
    autoFit.value = false;
    zoom.value = clampZoom(next);
}

function fitToScreen(): void {
    autoFit.value = true;
    zoom.value = clampZoom(fitZoom.value);
}

// 画布上滚轮直接缩放（触控板与鼠标一致），不依赖 Ctrl。
function onWheel(event: WheelEvent): void {
    event.preventDefault();
    setZoom(zoom.value + (event.deltaY < 0 ? 0.1 : -0.1));
}

useHotkeys([
    {
        keys: "delete",
        handler: () => {
            if (selectedRegion.value >= 0) deleteRegion(selectedRegion.value);
        },
    },
    {
        keys: "backspace",
        handler: () => {
            if (selectedRegion.value >= 0) deleteRegion(selectedRegion.value);
        },
    },
    { keys: "arrowleft", handler: (event) => nudge(event.shiftKey ? -10 : -1, 0) },
    { keys: "arrowright", handler: (event) => nudge(event.shiftKey ? 10 : 1, 0) },
    { keys: "arrowup", handler: (event) => nudge(0, event.shiftKey ? -10 : -1) },
    { keys: "arrowdown", handler: (event) => nudge(0, event.shiftKey ? 10 : 1) },
    { keys: "mod+d", handler: () => duplicateSelected() },
    {
        keys: "escape",
        handler: () => {
            selectedRegion.value = -1;
        },
    },
]);

onBeforeUnmount(() => observer?.disconnect());

function pickFiles(): void {
    fileInput.value?.click();
}

async function onFilesPicked(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const files = Array.from(input.files ?? []);
    input.value = "";
    await upload(files);
}

async function onDrop(event: DragEvent): Promise<void> {
    dragOver.value = false;
    const files = Array.from(event.dataTransfer?.files ?? []).filter(
        (file) => file.type.startsWith("image/") || /\.(webp|png|jpe?g|gif|bmp)$/i.test(file.name),
    );
    await upload(files);
}

async function upload(files: File[]): Promise<void> {
    if (files.length === 0) return;
    ui.busy = true;
    try {
        let last = "";
        for (const [i, file] of files.entries()) {
            notify(`正在上传 ${i + 1}/${files.length}：${file.name}`);
            try {
                const info = await api.uploadImage(props.id, file);
                upsertFile(info);
                mutate((meta) => {
                    meta.click_images.push({ file: info.name, regions: [] });
                });
                last = info.name;
            } catch (err) {
                notify(`上传 ${file.name} 失败：${(err as Error).message}`);
            }
        }
        if (last) selectImage(last);
        notify(`已导入 ${files.length} 张，请框选区域`);
    } finally {
        ui.busy = false;
    }
}

async function removeImage(file: string): Promise<void> {
    const ok = await askConfirm({
        title: "移除 Click 图片",
        message: `从素材包中移除「${file}」及其区域？`,
        confirmText: "移除",
        danger: true,
    });
    if (!ok) return;
    const indexOf = pack.meta.click_images.findIndex((image) => image.file === file);
    if (indexOf < 0) return;
    mutate((meta) => {
        meta.click_images.splice(indexOf, 1);
    });
    const saved = await savePack();
    if (!saved) return;
    try {
        await api.deleteFile(props.id, file);
    } catch (err) {
        notify(`已从列表移除；文件删除失败：${(err as Error).message}`);
    }
    selectImage(pack.meta.click_images[0]?.file ?? "");
}

function regionCount(file: string): number {
    return pack.meta.click_images.find((image) => image.file === file)?.regions.length ?? 0;
}
</script>

<template>
    <div v-if="pack.id === props.id" class="space-y-6">
        <div class="flex flex-wrap items-baseline gap-3">
            <h1 class="text-2xl font-bold tracking-tight">Click 图片</h1>
            <span class="text-xs text-on-background/40 tabular-nums">{{ pack.meta.click_images.length }}</span>
            <AnriButton class="ml-auto" size="sm" @click="pickFiles">
                <template #icon><ArrowDownTrayIcon class="h-4 w-4" /></template>
                导入
            </AnriButton>
            <input ref="fileInput" type="file" class="hidden" multiple accept="image/*" @change="onFilesPicked" />
        </div>

        <div
            v-if="pack.meta.click_images.length > 0"
            class="flex gap-2 overflow-x-auto pb-1"
            @dragover.prevent="dragOver = true"
            @dragleave.prevent="dragOver = false"
            @drop.prevent="onDrop"
        >
            <div v-for="image in pack.meta.click_images" :key="image.file" class="group relative shrink-0">
                <button
                    type="button"
                    class="h-16 w-16 overflow-hidden rounded-xl bg-surface/60 ring-primary/40 transition-shadow duration-200 hover:ring-2"
                    :class="image.file === selectedFile ? 'ring-2 ring-primary' : ''"
                    :title="`${image.file} · ${regionCount(image.file)} 个区域`"
                    @click="selectImage(image.file)"
                >
                    <img
                        :src="api.fileUrl(props.id, image.file, 96, fileVersion.get(image.file))"
                        alt=""
                        class="h-full w-full object-cover"
                        loading="lazy"
                    />
                </button>
                <button
                    type="button"
                    class="absolute -top-1 -right-1 flex h-5 w-5 items-center justify-center rounded-full bg-surface text-on-background/35 transition-colors duration-200 hover:text-primary"
                    :aria-label="`移除 ${image.file}`"
                    @click="removeImage(image.file)"
                >
                    <TrashIcon class="h-3 w-3" />
                </button>
            </div>
        </div>

        <div v-else class="empty-state" @dragover.prevent="dragOver = true" @drop.prevent="onDrop">
            还没有 Click 图片，拖入图片或点「导入」
        </div>

        <div v-if="selectedImage" class="space-y-4">
            <div class="flex flex-wrap items-center gap-2">
                <h2 class="min-w-0 truncate text-sm text-on-background/60">{{ selectedImage.file }}</h2>
                <span v-if="activeTag" class="rounded-lg bg-primary/10 px-2 py-0.5 text-[11px] text-primary">
                    绘制目标：{{ activeTag }}
                </span>
                <div class="ml-auto flex items-center gap-0.5">
                    <IconButton label="缩小" @click="setZoom(zoom - 0.1)">
                        <MagnifyingGlassMinusIcon class="h-4 w-4" />
                    </IconButton>
                    <IconButton label="放大" @click="setZoom(zoom + 0.1)">
                        <MagnifyingGlassPlusIcon class="h-4 w-4" />
                    </IconButton>
                    <button
                        type="button"
                        class="rounded-lg px-2 py-1 text-[11px] text-on-background/50 tabular-nums transition-colors duration-200 hover:bg-on-background/5"
                        title="适应窗口"
                        @click="fitToScreen"
                    >
                        适应
                    </button>
                    <button
                        type="button"
                        class="rounded-lg px-2 py-1 text-[11px] text-on-background/50 tabular-nums transition-colors duration-200 hover:bg-on-background/5"
                        title="恢复到 100%"
                        @click="setZoom(1)"
                    >
                        {{ Math.round(zoom * 100) }}%
                    </button>
                    <button
                        type="button"
                        class="ml-1 rounded-lg px-2 py-1 text-xs text-on-background/45 transition-colors duration-200 hover:bg-on-background/5 disabled:opacity-40"
                        :disabled="regions.length === 0"
                        @click="clearAll"
                    >
                        清空
                    </button>
                </div>
            </div>

            <div class="grid gap-6 xl:grid-cols-[minmax(0,1fr)_280px]">
                <div ref="canvas" class="max-h-[70vh] overflow-auto rounded-xl bg-surface/50 p-2">
                    <div
                        ref="content"
                        class="relative touch-none select-none"
                        :style="{ width: `${contentWidth}px`, height: `${contentHeight}px` }"
                        @pointerdown="onPointerDown"
                        @pointermove="onPointerMove"
                        @pointerup="onPointerUp"
                        @pointercancel="onPointerUp"
                        @wheel="onWheel"
                    >
                        <img
                            :src="
                                api.fileUrl(
                                    props.id,
                                    selectedImage.file,
                                    undefined,
                                    fileVersion.get(selectedImage.file),
                                )
                            "
                            alt=""
                            class="pointer-events-none absolute inset-0 h-full w-full select-none"
                            draggable="false"
                            @load="onImageLoad"
                        />
                        <div
                            v-for="(region, index) in regions"
                            :key="index"
                            class="absolute rounded-md"
                            :style="{
                                left: `${region.x * scale}px`,
                                top: `${region.y * scale}px`,
                                width: `${region.width * scale}px`,
                                height: `${region.height * scale}px`,
                                outline: `2px solid ${colorOf(region.tag)}`,
                                backgroundColor: `color-mix(in srgb, ${colorOf(region.tag)} ${index === selectedRegion ? '28%' : '14%'}, transparent)`,
                            }"
                        >
                            <span
                                class="absolute -top-5 left-0 max-w-full truncate rounded px-1 text-[10px] text-on-primary"
                                :style="{ backgroundColor: colorOf(region.tag) }"
                            >
                                {{ region.tag || "未标记" }}
                            </span>
                            <template v-if="index === selectedRegion">
                                <span
                                    v-for="corner in ['nw', 'ne', 'sw', 'se'] as const"
                                    :key="corner"
                                    class="absolute h-2.5 w-2.5 rounded-sm bg-background"
                                    :style="{ boxShadow: `0 0 0 1.5px ${colorOf(region.tag)}` }"
                                    :class="{
                                        '-top-1.5 -left-1.5': corner === 'nw',
                                        '-top-1.5 -right-1.5': corner === 'ne',
                                        '-bottom-1.5 -left-1.5': corner === 'sw',
                                        '-bottom-1.5 -right-1.5': corner === 'se',
                                    }"
                                />
                            </template>
                        </div>
                        <div
                            v-if="preview"
                            class="absolute rounded-md border-2 border-dashed border-primary bg-primary/15"
                            :style="{
                                left: `${preview.x * scale}px`,
                                top: `${preview.y * scale}px`,
                                width: `${preview.w * scale}px`,
                                height: `${preview.h * scale}px`,
                            }"
                        />
                        <div
                            v-if="natural.width === 0"
                            class="absolute inset-0 flex items-center justify-center text-xs text-on-background/40"
                        >
                            图片加载中…
                        </div>
                    </div>
                </div>

                <aside
                    class="space-y-3 xl:sticky xl:top-24 xl:max-h-[calc(100vh-7rem)] xl:self-start xl:overflow-y-auto xl:pr-1"
                >
                    <div v-if="selectedImage" class="space-y-1.5">
                        <p class="field-label">作品</p>
                        <TagChipsInput
                            :model-value="selectedImage.work ? [selectedImage.work] : []"
                            :suggestions="workOptions"
                            :max-tags="1"
                            placeholder="标注作品"
                            input-label="作品来源"
                            @update:model-value="setSelectedWork"
                        />
                    </div>

                    <div class="flex items-baseline gap-2">
                        <h3 class="text-sm font-medium text-on-background/50">标签分组</h3>
                        <span class="ml-auto text-xs text-on-background/40 tabular-nums"
                            >{{ regions.length }} 个区域</span
                        >
                    </div>

                    <p v-if="groups.length === 0" class="py-6 text-xs text-on-background/40">
                        在画布上拖出矩形即可新建区域
                    </p>

                    <div
                        v-for="group in groups"
                        :key="group.tag || '__empty'"
                        class="space-y-2 rounded-xl bg-surface/50 p-3"
                    >
                        <div class="flex items-center gap-1.5">
                            <span class="h-2.5 w-2.5 rounded-full" :style="{ backgroundColor: group.color }" />
                            <span class="min-w-0 truncate text-xs font-medium">{{ group.tag || "未标记" }}</span>
                            <span class="text-[10px] text-on-background/40 tabular-nums">{{ group.rows.length }}</span>
                            <button
                                type="button"
                                class="ml-auto rounded-lg px-1.5 py-0.5 text-[10px] transition-colors duration-200"
                                :class="
                                    activeTag === group.tag
                                        ? 'bg-primary/10 text-primary'
                                        : 'text-on-background/40 hover:bg-on-background/5'
                                "
                                title="设为绘制目标：新建区域归入此标签"
                                @click="setActiveTag(group.tag)"
                            >
                                绘制
                            </button>
                            <button
                                type="button"
                                class="rounded-lg px-1 py-0.5 text-on-background/35 transition-colors duration-200 hover:bg-on-background/5 hover:text-primary"
                                aria-label="删除该标签下的全部区域"
                                @click="deleteGroup(group.tag)"
                            >
                                <TrashIcon class="h-3.5 w-3.5" />
                            </button>
                        </div>

                        <div v-for="row in group.rows" :key="row.index" class="space-y-1">
                            <TagChipsInput
                                :model-value="row.region.tag ? [row.region.tag] : []"
                                :grouped-suggestions="index.groupedSuggestions.value"
                                :max-tags="1"
                                :describe="describe"
                                placeholder="标签"
                                @update:model-value="(value) => setRegionTag(row.index, value)"
                            />
                            <div class="flex items-center gap-2">
                                <button type="button" class="code-text" @click="selectedRegion = row.index">
                                    {{ description(row.region) }}
                                </button>
                                <button
                                    type="button"
                                    class="ml-auto text-[10px] text-on-background/35 hover:text-primary"
                                    @click="deleteRegion(row.index)"
                                >
                                    删除
                                </button>
                            </div>
                        </div>
                    </div>

                    <p class="text-[11px] leading-relaxed text-on-background/35">
                        空白处拖动新建；拖四角缩放；Delete 删除；Ctrl+D 复制。
                    </p>
                </aside>
            </div>
        </div>

        <div v-else-if="pack.meta.click_images.length === 0" class="py-10 text-center text-sm text-on-background/40">
            选择一张图片，或先导入
        </div>
    </div>

    <div v-else class="empty-state">正在打开素材包 {{ props.id }}…</div>
</template>
