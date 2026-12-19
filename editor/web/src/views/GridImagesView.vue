<script setup lang="ts">
import { AnriButton, AnriPagination, AnriSpinner } from "anri-ui";
import { ArrowDownTrayIcon, PhotoIcon, TrashIcon } from "@heroicons/vue/24/outline";
import { computed, nextTick, onMounted, ref, watch } from "vue";
import { useRoute } from "vue-router";

import { api } from "../api/client";
import type { ImageFile } from "../api/types";
import CropDialog from "../components/CropDialog.vue";
import IconButton from "../components/IconButton.vue";
import SuggestInput from "../components/SuggestInput.vue";
import TagChipsInput from "../components/TagChipsInput.vue";
import { useTagIndex } from "../composables/useTagIndex";
import {
    characterOptions,
    mutate,
    openPack,
    pack,
    referencedFiles,
    savePack,
    upsertFile,
    workOptions,
} from "../stores/pack";
import { askConfirm, notify, ui } from "../stores/ui";

const PAGE_SIZE = 24;

const props = defineProps<{ id: string }>();
const route = useRoute();
const index = useTagIndex(() => pack.meta);

const filter = ref<"all" | "untagged">("all");
const page = ref(1);
const importing = ref(false);
const dragOver = ref(false);
const fileInput = ref<HTMLInputElement | null>(null);
const highlight = ref("");
const queue = ref<string[]>([]);
const cropTarget = ref<string | null>(null);
const cardRefs = new Map<string, HTMLElement>();
let highlightTimer = 0;

const fileVersion = computed(() => {
    const map = new Map<string, ImageFile>();
    for (const file of pack.files) map.set(file.name, file);
    return map;
});

const allCards = computed(() =>
    pack.meta.grid_images
        .map((image, index) => ({ image, index, meta: fileVersion.value.get(image.file) }))
        .filter((card) => (filter.value === "all" ? true : card.image.tags.length === 0)),
);

const pageCount = computed(() => Math.max(1, Math.ceil(allCards.value.length / PAGE_SIZE)));

const cards = computed(() => {
    const start = (page.value - 1) * PAGE_SIZE;
    return allCards.value.slice(start, start + PAGE_SIZE);
});

const cropOpen = computed({
    get: () => cropTarget.value !== null,
    set: (value: boolean) => {
        if (!value) cropTarget.value = null;
    },
});

const untaggedCount = computed(() => pack.meta.grid_images.filter((image) => image.tags.length === 0).length);

watch(filter, () => {
    page.value = 1;
});

watch(
    () => route.query.file,
    (file) => {
        if (typeof file === "string" && file) void revealCard(file);
    },
);

onMounted(async () => {
    if (pack.id !== props.id) await openPack(props.id);
    const file = route.query.file;
    if (typeof file === "string" && file) await revealCard(file);
});

function setCardRef(file: string, element: Element | null): void {
    if (element instanceof HTMLElement) cardRefs.set(file, element);
    else cardRefs.delete(file);
}

// revealCard 切到目标图片所在的页，滚动到卡片并高亮；
// 高亮保持到用户开始操作，另设超时兜底。
async function revealCard(file: string): Promise<void> {
    highlight.value = file;
    filter.value = "all";
    const index = allCards.value.findIndex((card) => card.image.file === file);
    if (index >= 0) page.value = Math.floor(index / PAGE_SIZE) + 1;
    await nextTick();
    cardRefs.get(file)?.scrollIntoView({ block: "center", behavior: "smooth" });
    window.clearTimeout(highlightTimer);
    highlightTimer = window.setTimeout(() => {
        if (highlight.value === file) highlight.value = "";
    }, 15000);
    window.addEventListener("pointerdown", clearHighlight, { once: true });
    window.addEventListener("wheel", clearHighlight, { once: true, passive: true });
}

function clearHighlight(): void {
    window.clearTimeout(highlightTimer);
    highlight.value = "";
    window.removeEventListener("pointerdown", clearHighlight);
    window.removeEventListener("wheel", clearHighlight);
}

function onPageChange(next: number): void {
    page.value = Math.min(pageCount.value, Math.max(1, next));
    window.scrollTo({ top: 0, behavior: "smooth" });
}

function thumbUrl(name: string): string {
    return api.fileUrl(props.id, name, 400, String(new Date(fileVersion.value.get(name)?.updated_at ?? 0).getTime()));
}

function describe(key: string): string {
    const usage = index.map.value.get(key);
    if (!usage) return "";
    const parts: string[] = [];
    if (usage.gridCount) parts.push(`${usage.gridCount} 图`);
    if (usage.clickCount) parts.push(`${usage.clickCount} 区域`);
    return parts.join(" · ");
}

function setTags(indexOfCard: number, tags: string[]): void {
    mutate((meta) => {
        const image = meta.grid_images[indexOfCard];
        if (image) image.tags = tags;
    });
}

function setWork(indexOfCard: number, work: string): void {
    mutate((meta) => {
        const image = meta.grid_images[indexOfCard];
        if (image) image.work = work;
    });
}

function setCharacter(indexOfCard: number, character: string): void {
    mutate((meta) => {
        const image = meta.grid_images[indexOfCard];
        if (image) image.character = character;
    });
}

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
    if (files.length === 0 || importing.value) return;
    importing.value = true;
    ui.busy = true;
    const added: string[] = [];
    try {
        for (const [i, file] of files.entries()) {
            notify(`正在上传 ${i + 1}/${files.length}：${file.name}`);
            try {
                const info = await api.uploadImage(props.id, file);
                upsertFile(info);
                mutate((meta) => {
                    meta.grid_images.push({ file: info.name, tags: [] });
                });
                added.push(info.name);
            } catch (err) {
                notify(`上传 ${file.name} 失败：${(err as Error).message}`);
            }
        }
        if (added.length > 0) {
            queue.value = [...queue.value, ...added];
            cropTarget.value = queue.value[0] ?? null;
            notify(`已导入 ${added.length} 张，请裁剪并打标签`);
        }
    } finally {
        importing.value = false;
        ui.busy = false;
    }
}

function startCrop(name: string): void {
    queue.value = [name];
    cropTarget.value = name;
}

function onCropDone(file: ImageFile): void {
    upsertFile(file);
    advanceQueue();
}

function onCropSkipped(): void {
    advanceQueue();
}

function advanceQueue(): void {
    queue.value = queue.value.slice(1);
    cropTarget.value = queue.value[0] ?? null;
}

function skipRest(): void {
    queue.value = [];
    cropTarget.value = null;
    notify("已跳过剩余裁剪");
}

async function resetCrop(name: string): Promise<void> {
    try {
        const info = await api.resetCrop(props.id, name);
        upsertFile(info);
        notify(`已还原 ${name}`);
    } catch (err) {
        notify((err as Error).message);
    }
}

async function removeImage(name: string): Promise<void> {
    const ok = await askConfirm({
        title: "移除 Grid 图片",
        message: `从素材包中移除「${name}」？\n若该文件未被其他条目引用，磁盘上的图片也会被删除。`,
        confirmText: "移除",
        danger: true,
    });
    if (!ok) return;
    const indexOf = pack.meta.grid_images.findIndex((image) => image.file === name);
    if (indexOf < 0) return;
    mutate((meta) => {
        meta.grid_images.splice(indexOf, 1);
    });
    if (page.value > pageCount.value) page.value = pageCount.value;
    const saved = await savePack();
    if (!saved) return;
    if (!referencedFiles.value.has(name.toLowerCase())) {
        try {
            await api.deleteFile(props.id, name);
            notify(`已移除 ${name} 并删除文件`);
        } catch (err) {
            notify(`已从列表移除；文件删除失败：${(err as Error).message}`);
        }
    } else {
        notify(`已从列表移除；文件仍被 Click 图片引用，保留在磁盘。`);
    }
}
</script>

<template>
    <div v-if="pack.id === props.id" class="space-y-6">
        <div class="flex flex-wrap items-baseline gap-3">
            <h1 class="text-2xl font-bold tracking-tight">Grid 图片</h1>
            <span class="text-xs text-on-background/40 tabular-nums">{{ pack.meta.grid_images.length }}</span>
            <div class="ml-auto flex items-center gap-1">
                <button
                    type="button"
                    class="rounded-lg px-2 py-1 text-xs transition-colors duration-200"
                    :class="
                        filter === 'all'
                            ? 'bg-primary/10 text-primary'
                            : 'text-on-background/45 hover:bg-on-background/5'
                    "
                    @click="filter = 'all'"
                >
                    全部
                </button>
                <button
                    type="button"
                    class="rounded-lg px-2 py-1 text-xs transition-colors duration-200"
                    :class="
                        filter === 'untagged'
                            ? 'bg-primary/10 text-primary'
                            : 'text-on-background/45 hover:bg-on-background/5'
                    "
                    @click="filter = 'untagged'"
                >
                    未打标签 {{ untaggedCount }}
                </button>
                <AnriButton size="sm" :loading="importing" @click="pickFiles">
                    <template #icon><ArrowDownTrayIcon class="h-4 w-4" /></template>
                    导入
                </AnriButton>
                <input ref="fileInput" type="file" class="hidden" multiple accept="image/*" @change="onFilesPicked" />
            </div>
        </div>

        <div
            class="rounded-xl transition-colors duration-200"
            :class="dragOver ? 'bg-primary/5' : ''"
            @dragover.prevent="dragOver = true"
            @dragleave.prevent="dragOver = false"
            @drop.prevent="onDrop"
        >
            <div v-if="allCards.length === 0" class="empty-state">
                <PhotoIcon class="mx-auto mb-3 h-8 w-8 text-on-background/20" />
                <p>{{ filter === "untagged" ? "没有未打标签的图片" : "还没有 Grid 图片，拖入图片或点「导入」" }}</p>
            </div>

            <ul v-else class="grid grid-cols-1 gap-x-5 gap-y-8 sm:grid-cols-2 md:grid-cols-3 xl:grid-cols-4">
                <!-- isolate 使 -z-10 高亮环不逃出卡片，也令每张卡片成为独立堆叠上下文；
                     输入聚焦时提升整卡层级，候选浮层才能盖住相邻卡片 -->
                <li
                    v-for="card in cards"
                    :key="card.image.file"
                    :ref="(element) => setCardRef(card.image.file, element as Element | null)"
                    class="grid-card relative isolate min-w-0 transition-opacity duration-300 focus-within:z-30"
                    :class="highlight && highlight !== card.image.file ? 'opacity-35' : ''"
                >
                    <Transition
                        enter-active-class="transition-opacity duration-300 ease-out"
                        enter-from-class="opacity-0"
                        leave-active-class="transition-opacity duration-500 ease-out"
                        leave-to-class="opacity-0"
                    >
                        <span
                            v-if="highlight === card.image.file"
                            class="pointer-events-none absolute -inset-3 -z-10 rounded-2xl bg-primary/10"
                            aria-hidden="true"
                        />
                    </Transition>
                    <span
                        v-if="highlight === card.image.file"
                        class="card-flash pointer-events-none absolute -inset-3 z-10 rounded-2xl bg-primary"
                        aria-hidden="true"
                    />
                    <div class="relative aspect-square overflow-hidden rounded-xl bg-surface/60">
                        <img
                            :src="thumbUrl(card.image.file)"
                            :alt="card.image.file"
                            class="h-full w-full object-cover"
                            loading="lazy"
                        />
                        <span
                            v-if="card.image.tags.length === 0"
                            class="absolute top-2 left-2 rounded-md bg-primary px-1.5 py-0.5 text-[10px] text-on-primary"
                        >
                            未打标签
                        </span>
                        <span
                            v-if="card.meta"
                            class="absolute right-2 bottom-2 rounded-md bg-black/45 px-1.5 py-0.5 text-[10px] text-white tabular-nums"
                        >
                            {{ card.meta.width }}×{{ card.meta.height }}
                        </span>
                    </div>

                    <p class="truncate text-xs text-on-background/60" :title="card.image.file">{{ card.image.file }}</p>

                    <SuggestInput
                        :model-value="card.image.work ?? ''"
                        :suggestions="workOptions"
                        input-label="作品"
                        placeholder="标注作品"
                        @update:model-value="(value) => setWork(card.index, value)"
                    />

                    <SuggestInput
                        :model-value="card.image.character ?? ''"
                        :suggestions="characterOptions"
                        input-label="角色"
                        placeholder="标注角色"
                        @update:model-value="(value) => setCharacter(card.index, value)"
                    />

                    <TagChipsInput
                        :model-value="card.image.tags"
                        :grouped-suggestions="index.groupedSuggestions.value"
                        :describe="describe"
                        :invalid="card.image.tags.length === 0"
                        placeholder="添加标签"
                        @update:model-value="(value) => setTags(card.index, value)"
                    />

                    <div class="flex items-center gap-0.5 text-xs">
                        <button
                            type="button"
                            class="rounded-lg px-2 py-1 text-on-background/55 transition-colors duration-200 hover:bg-on-background/5 hover:text-on-background"
                            @click="startCrop(card.image.file)"
                        >
                            重新取景
                        </button>
                        <button
                            type="button"
                            class="rounded-lg px-2 py-1 text-on-background/55 transition-colors duration-200 hover:bg-on-background/5 hover:text-on-background"
                            @click="resetCrop(card.image.file)"
                        >
                            还原
                        </button>
                        <IconButton class="ml-auto" label="移除这张图片" @click="removeImage(card.image.file)">
                            <TrashIcon class="h-4 w-4" />
                        </IconButton>
                    </div>
                </li>
            </ul>
        </div>

        <div v-if="pageCount > 1" class="flex justify-center">
            <AnriPagination
                :current-page="page"
                :total-pages="pageCount"
                :loading="importing"
                @page-change="onPageChange"
            />
        </div>

        <div v-if="importing" class="flex items-center gap-2 text-xs text-on-background/45">
            <AnriSpinner size="sm" />
            正在处理图片…
        </div>

        <CropDialog
            v-model="cropOpen"
            :pack-id="props.id"
            :name="cropTarget ?? ''"
            :queue-length="queue.length"
            @done="onCropDone"
            @derived="upsertFile"
            @skipped="onCropSkipped"
            @skip-all="skipRest"
        />
    </div>

    <div v-else class="empty-state">正在打开素材包 {{ props.id }}…</div>
</template>

<style scoped>
/* 卡片是外层网格的 subgrid：同一行卡片的图片、文件名、作品、角色、标签与操作栏各占一行，
   每行按该行卡片里最高的一张取高，输入框因此横向对齐。不支持 subgrid 的浏览器退化为逐项堆叠。 */
.grid-card {
    display: grid;
    gap: 8px;
}

@supports (grid-template-rows: subgrid) {
    .grid-card {
        grid-row: span 6;
        grid-template-rows: subgrid;
    }
}

.card-flash {
    animation: card-flash 1.5s ease-out both;
}

@keyframes card-flash {
    0% {
        opacity: 0;
    }
    18% {
        opacity: 0.38;
    }
    50% {
        opacity: 0.06;
    }
    78% {
        opacity: 0.26;
    }
    100% {
        opacity: 0;
    }
}

@media (prefers-reduced-motion: reduce) {
    .card-flash {
        animation: none;
        opacity: 0;
    }
}
</style>

