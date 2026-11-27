<script setup lang="ts">
import { AnriButton, AnriInput, AnriSpinner } from "anri-ui";
import { XMarkIcon } from "@heroicons/vue/24/outline";
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from "vue";

import { api } from "../api/client";
import type { ImageFile } from "../api/types";
import { pack } from "../stores/pack";
import { askConfirm, notify } from "../stores/ui";
import IconButton from "./IconButton.vue";

const model = defineModel<boolean>({ default: false });

const props = defineProps<{
    packId: string;
    name: string;
    queueLength?: number;
}>();

const emit = defineEmits<{
    (event: "done", file: ImageFile): void;
    (event: "derived", file: ImageFile): void;
    (event: "skipped"): void;
    (event: "skip-all"): void;
}>();

const stage = ref<HTMLElement | null>(null);
const imageUrl = ref("");
const natural = reactive({ width: 0, height: 0 });
const box = reactive({ x: 0, y: 0, size: 0 });
const view = reactive({ scale: 0, ox: 0, oy: 0 });
const loading = ref(false);
const saving = ref(false);
const deriving = ref(false);
const deriveName = ref("");
const failed = ref("");

const maxSize = computed(() => Math.min(natural.width, natural.height));
const percent = computed(() => (maxSize.value > 0 ? Math.round((box.size / maxSize.value) * 100) : 0));

type Mode = "none" | "move" | "nw" | "ne" | "sw" | "se";
const drag = reactive({ mode: "none" as Mode, startX: 0, startY: 0, x: 0, y: 0, size: 0 });

let resizeObserver: ResizeObserver | null = null;

function open(): void {
    failed.value = "";
    loading.value = true;
    natural.width = 0;
    natural.height = 0;
    view.scale = 0;
    suggestDeriveName();
    // 取景原图 URL；服务端缺少缓存时会即时生成。
    imageUrl.value = `${api.originalUrl(props.packId, props.name)}&t=${Date.now()}`;
}

async function onImageLoad(event: Event): Promise<void> {
    const img = event.target as HTMLImageElement;
    natural.width = img.naturalWidth;
    natural.height = img.naturalHeight;
    loading.value = false;
    await nextTick();
    measure();
    await restoreBox();
}

// restoreBox 优先恢复上次的裁剪区域，没有记录时回到居中的最大方框。
async function restoreBox(): Promise<void> {
    try {
        const state = await api.cropState(props.packId, props.name);
        const rect = state.rect;
        if (rect && rect.size > 0 && rect.size <= maxSize.value) {
            box.size = rect.size;
            box.x = Math.min(natural.width - rect.size, Math.max(0, rect.x));
            box.y = Math.min(natural.height - rect.size, Math.max(0, rect.y));
            return;
        }
    } catch {
        // 读取失败按没有记录处理。
    }
    resetBox();
}

function onImageError(): void {
    loading.value = false;
    failed.value = "无法加载取景原图";
}

function measure(): void {
    const el = stage.value;
    if (!el || natural.width <= 0 || natural.height <= 0) return;
    const width = el.clientWidth;
    const height = el.clientHeight;
    if (width <= 0 || height <= 0) return;
    const scale = Math.min(width / natural.width, height / natural.height);
    view.scale = scale;
    view.ox = (width - natural.width * scale) / 2;
    view.oy = (height - natural.height * scale) / 2;
}

function resetBox(): void {
    const size = maxSize.value;
    box.size = size;
    box.x = Math.round((natural.width - size) / 2);
    box.y = Math.round((natural.height - size) / 2);
}

function setSize(size: number, anchorCenter = true): void {
    if (maxSize.value <= 0) return;
    const next = Math.min(maxSize.value, Math.max(16, Math.round(size)));
    if (anchorCenter) {
        const cx = box.x + box.size / 2;
        const cy = box.y + box.size / 2;
        box.size = next;
        box.x = Math.min(natural.width - next, Math.max(0, Math.round(cx - next / 2)));
        box.y = Math.min(natural.height - next, Math.max(0, Math.round(cy - next / 2)));
    } else {
        box.size = next;
        box.x = Math.min(box.x, natural.width - next);
        box.y = Math.min(box.y, natural.height - next);
    }
}

const boxRect = computed(() => ({
    left: view.ox + box.x * view.scale,
    top: view.oy + box.y * view.scale,
    size: box.size * view.scale,
}));

function toStage(event: PointerEvent): { x: number; y: number } {
    const el = stage.value;
    if (!el) return { x: 0, y: 0 };
    const rect = el.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
}

function hitTest(point: { x: number; y: number }): Mode {
    const rect = boxRect.value;
    const threshold = 14;
    const left = rect.left;
    const top = rect.top;
    const right = left + rect.size;
    const bottom = top + rect.size;
    const nearLeft = Math.abs(point.x - left) < threshold;
    const nearRight = Math.abs(point.x - right) < threshold;
    const nearTop = Math.abs(point.y - top) < threshold;
    const nearBottom = Math.abs(point.y - bottom) < threshold;

    if (nearLeft && nearTop) return "nw";
    if (nearRight && nearTop) return "ne";
    if (nearLeft && nearBottom) return "sw";
    if (nearRight && nearBottom) return "se";
    if (point.x > left && point.x < right && point.y > top && point.y < bottom) return "move";
    return "none";
}

function onPointerDown(event: PointerEvent): void {
    if (loading.value || view.scale <= 0) return;
    const point = toStage(event);
    const mode = hitTest(point);
    if (mode === "none") return;
    drag.mode = mode;
    drag.startX = point.x;
    drag.startY = point.y;
    drag.x = box.x;
    drag.y = box.y;
    drag.size = box.size;
    (event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
    event.preventDefault();
}

function onPointerMove(event: PointerEvent): void {
    const el = stage.value;
    if (!el) return;
    const point = toStage(event);
    if (drag.mode === "none") {
        const mode = hitTest(point);
        el.style.cursor =
            mode === "move"
                ? "grab"
                : mode === "nw" || mode === "se"
                  ? "nwse-resize"
                  : mode === "ne" || mode === "sw"
                    ? "nesw-resize"
                    : "default";
        return;
    }
    if (view.scale <= 0) return;
    const dx = (point.x - drag.startX) / view.scale;
    const dy = (point.y - drag.startY) / view.scale;

    if (drag.mode === "move") {
        box.x = Math.min(natural.width - box.size, Math.max(0, Math.round(drag.x + dx)));
        box.y = Math.min(natural.height - box.size, Math.max(0, Math.round(drag.y + dy)));
        return;
    }

    const startLeft = drag.x;
    const startTop = drag.y;
    const startRight = drag.x + drag.size;
    const startBottom = drag.y + drag.size;
    let size = drag.size;
    let left = startLeft;
    let top = startTop;

    if (drag.mode === "se") {
        size = Math.max(drag.size + dx, drag.size + dy);
        size = Math.min(size, Math.min(natural.width - startLeft, natural.height - startTop));
    } else if (drag.mode === "ne") {
        size = Math.max(drag.size + dx, drag.size - dy);
        size = Math.min(size, Math.min(natural.width - startLeft, startBottom));
        top = startBottom - size;
    } else if (drag.mode === "sw") {
        size = Math.max(drag.size - dx, drag.size + dy);
        size = Math.min(size, Math.min(startRight, natural.height - startTop));
        left = startRight - size;
    } else {
        size = Math.max(drag.size - dx, drag.size - dy);
        size = Math.min(size, Math.min(startRight, startBottom));
        left = startRight - size;
        top = startBottom - size;
    }

    size = Math.max(16, Math.round(size));
    box.size = size;
    box.x = Math.min(natural.width - size, Math.max(0, Math.round(left)));
    box.y = Math.min(natural.height - size, Math.max(0, Math.round(top)));
}

function onPointerUp(event: PointerEvent): void {
    if (drag.mode === "none") return;
    drag.mode = "none";
    (event.currentTarget as HTMLElement).releasePointerCapture(event.pointerId);
}

function onWheel(event: WheelEvent): void {
    if (view.scale <= 0 || drag.mode !== "none") return;
    event.preventDefault();
    const step = Math.max(1, Math.round(maxSize.value * 0.02));
    setSize(box.size + (event.deltaY < 0 ? step : -step));
}

function onSlider(event: Event): void {
    const value = Number((event.target as HTMLInputElement).value);
    if (Number.isNaN(value)) return;
    setSize((maxSize.value * value) / 100);
}

function onKeydown(event: KeyboardEvent): void {
    if (!model.value || view.scale <= 0) return;
    const target = event.target as HTMLElement | null;
    if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA")) return;
    const step = event.shiftKey ? 10 : 1;
    switch (event.key) {
        case "ArrowLeft":
            event.preventDefault();
            box.x = Math.max(0, box.x - step);
            break;
        case "ArrowRight":
            event.preventDefault();
            box.x = Math.min(natural.width - box.size, box.x + step);
            break;
        case "ArrowUp":
            event.preventDefault();
            box.y = Math.max(0, box.y - step);
            break;
        case "ArrowDown":
            event.preventDefault();
            box.y = Math.min(natural.height - box.size, box.y + step);
            break;
        case "Enter":
            event.preventDefault();
            void confirm();
            break;
        case "Escape":
            event.preventDefault();
            skip();
            break;
        default:
            break;
    }
}

async function confirm(): Promise<void> {
    if (saving.value || box.size <= 0) return;
    saving.value = true;
    try {
        const file = await api.crop(props.packId, {
            source: props.name,
            name: props.name,
            x: box.x,
            y: box.y,
            size: box.size,
        });
        // 先关闭当前项，再通知调用方推进队列。
        model.value = false;
        emit("done", file);
    } catch (err) {
        notify((err as Error).message);
    } finally {
        saving.value = false;
    }
}

// suggestDeriveName 基于当前文件名给出一个不与现有文件冲突的派生名。
function suggestDeriveName(): void {
    const stem = props.name.replace(/\.webp$/i, "");
    const taken = new Set(pack.files.map((file) => file.name.toLowerCase()));
    let index = 1;
    while (taken.has(`${stem}_${index}.webp`)) index += 1;
    deriveName.value = `${stem}_${index}`;
}

// derive 把当前选框另存为新素材文件，源图保持不变，可继续框选下一张。
async function derive(): Promise<void> {
    const stem = deriveName.value.trim().replace(/\.webp$/i, "");
    if (!stem || deriving.value || saving.value || box.size <= 0) return;
    const name = `${stem}.webp`;
    if (pack.files.some((file) => file.name.toLowerCase() === name.toLowerCase())) {
        const ok = await askConfirm({ title: "覆盖文件", message: `「${name}」已存在，覆盖它？`, confirmText: "覆盖" });
        if (!ok) return;
    }
    deriving.value = true;
    try {
        const file = await api.crop(props.packId, {
            source: props.name,
            name,
            x: box.x,
            y: box.y,
            size: box.size,
        });
        emit("derived", file);
        notify(`已派生 ${file.name}`);
        suggestDeriveName();
    } catch (err) {
        notify((err as Error).message);
    } finally {
        deriving.value = false;
    }
}

function skip(): void {
    model.value = false;
    emit("skipped");
}

function skipAll(): void {
    model.value = false;
    emit("skip-all");
}

watch(
    model,
    async (visible) => {
        if (visible) {
            open();
            await nextTick();
            if (stage.value && !resizeObserver) {
                resizeObserver = new ResizeObserver(() => measure());
                resizeObserver.observe(stage.value);
            }
            window.addEventListener("keydown", onKeydown);
        } else {
            window.removeEventListener("keydown", onKeydown);
            resizeObserver?.disconnect();
            resizeObserver = null;
        }
    },
    { immediate: true },
);

// 队列切到下一张时重新载入取景原图。
watch(
    () => props.name,
    (name) => {
        if (model.value && name) open();
    },
);

onBeforeUnmount(() => {
    window.removeEventListener("keydown", onKeydown);
    resizeObserver?.disconnect();
});
</script>

<template>
    <Teleport to="body">
        <Transition
            enter-active-class="transition-opacity duration-200 ease-out"
            leave-active-class="transition-opacity duration-150 ease-in"
            enter-from-class="opacity-0"
            leave-to-class="opacity-0"
        >
            <div
                v-if="model"
                class="fixed inset-0 z-[90] flex flex-col bg-black/60 p-2 sm:p-5"
                role="dialog"
                aria-modal="true"
                aria-label="裁剪取景"
            >
                <div class="mx-auto flex h-full w-full max-w-6xl flex-col overflow-hidden rounded-2xl bg-surface">
                    <header class="flex flex-wrap items-center gap-2 px-4 py-3">
                        <div class="min-w-0">
                            <h2 class="text-sm font-semibold">调整 Grid 图片取景</h2>
                            <p class="truncate text-xs text-on-background/50">{{ name }}</p>
                        </div>
                        <p class="ml-auto hidden text-xs text-on-background/50 sm:block">
                            拖动移动，四角缩放，滚轮或滑杆调整
                        </p>
                        <IconButton label="关闭" @click="skip">
                            <XMarkIcon class="h-4 w-4" />
                        </IconButton>
                    </header>

                    <div
                        ref="stage"
                        class="relative min-h-0 flex-1 touch-none overflow-hidden bg-surface-container/50"
                        @pointerdown="onPointerDown"
                        @pointermove="onPointerMove"
                        @pointerup="onPointerUp"
                        @pointercancel="onPointerUp"
                        @wheel="onWheel"
                    >
                        <img
                            v-if="imageUrl"
                            :src="imageUrl"
                            alt=""
                            class="absolute max-w-none select-none transition-opacity duration-200"
                            :class="loading ? 'opacity-0' : 'opacity-100'"
                            :style="{
                                left: `${view.ox}px`,
                                top: `${view.oy}px`,
                                width: `${natural.width * view.scale}px`,
                                height: `${natural.height * view.scale}px`,
                            }"
                            draggable="false"
                            @load="onImageLoad"
                            @error="onImageError"
                        />
                        <div v-if="loading" class="absolute inset-0 flex items-center justify-center">
                            <AnriSpinner />
                        </div>
                        <p
                            v-else-if="failed"
                            class="absolute inset-0 flex items-center justify-center text-xs text-on-background/50"
                        >
                            {{ failed }}
                        </p>
                        <template v-else>
                            <template v-if="view.scale > 0">
                                <div
                                    class="absolute bg-black/55"
                                    :style="{
                                        left: `${view.ox}px`,
                                        top: `${view.oy}px`,
                                        width: `${natural.width * view.scale}px`,
                                        height: `${Math.max(0, boxRect.top - view.oy)}px`,
                                    }"
                                />
                                <div
                                    class="absolute bg-black/55"
                                    :style="{
                                        left: `${view.ox}px`,
                                        top: `${boxRect.top + boxRect.size}px`,
                                        width: `${natural.width * view.scale}px`,
                                        height: `${Math.max(0, natural.height * view.scale - (boxRect.top - view.oy) - boxRect.size)}px`,
                                    }"
                                />
                                <div
                                    class="absolute bg-black/55"
                                    :style="{
                                        left: `${view.ox}px`,
                                        top: `${boxRect.top}px`,
                                        width: `${Math.max(0, boxRect.left - view.ox)}px`,
                                        height: `${boxRect.size}px`,
                                    }"
                                />
                                <div
                                    class="absolute bg-black/55"
                                    :style="{
                                        left: `${boxRect.left + boxRect.size}px`,
                                        top: `${boxRect.top}px`,
                                        width: `${Math.max(0, natural.width * view.scale - (boxRect.left - view.ox) - boxRect.size)}px`,
                                        height: `${boxRect.size}px`,
                                    }"
                                />
                                <div
                                    class="absolute rounded-md ring-2 ring-primary"
                                    :style="{
                                        left: `${boxRect.left}px`,
                                        top: `${boxRect.top}px`,
                                        width: `${boxRect.size}px`,
                                        height: `${boxRect.size}px`,
                                    }"
                                >
                                    <span
                                        v-for="corner in ['nw', 'ne', 'sw', 'se'] as const"
                                        :key="corner"
                                        class="absolute h-2.5 w-2.5 rounded-sm bg-background ring-2 ring-primary"
                                        :class="{
                                            '-top-1.5 -left-1.5': corner === 'nw',
                                            '-top-1.5 -right-1.5': corner === 'ne',
                                            '-bottom-1.5 -left-1.5': corner === 'sw',
                                            '-bottom-1.5 -right-1.5': corner === 'se',
                                        }"
                                    />
                                    <span
                                        class="absolute top-1 left-1 rounded bg-primary px-1.5 py-0.5 text-[11px] text-on-primary tabular-nums"
                                    >
                                        {{ box.size }}×{{ box.size }}
                                    </span>
                                </div>
                            </template>
                        </template>
                    </div>

                    <footer class="flex flex-wrap items-center gap-3 px-4 py-3">
                        <label class="text-xs text-on-background/60" for="crop-size">裁剪大小</label>
                        <input
                            id="crop-size"
                            type="range"
                            min="1"
                            max="100"
                            :value="percent"
                            class="h-1 w-48 cursor-pointer appearance-none rounded-full bg-on-background/10 accent-[var(--primary)]"
                            @input="onSlider"
                        />
                        <span class="text-xs tabular-nums text-on-background/70">{{ box.size }}×{{ box.size }}</span>
                        <span class="text-[11px] text-on-background/40">
                            原图 {{ natural.width }}×{{ natural.height }}
                        </span>
                        <div class="flex items-center gap-2">
                            <div class="w-44">
                                <AnriInput
                                    v-model="deriveName"
                                    size="sm"
                                    placeholder="新素材名"
                                    @keydown.enter.prevent="derive"
                                />
                            </div>
                            <AnriButton variant="ghost" size="sm" :loading="deriving" @click="derive">
                                派生新素材
                            </AnriButton>
                        </div>
                        <div class="ml-auto flex items-center gap-2">
                            <AnriButton v-if="(queueLength ?? 0) > 1" variant="ghost" size="sm" @click="skipAll">
                                跳过剩余 {{ queueLength }} 张
                            </AnriButton>
                            <AnriButton variant="ghost" size="sm" @click="skip">跳过此图</AnriButton>
                            <AnriButton size="sm" :loading="saving" @click="confirm">确认裁剪</AnriButton>
                        </div>
                    </footer>
                </div>
            </div>
        </Transition>
    </Teleport>
</template>
