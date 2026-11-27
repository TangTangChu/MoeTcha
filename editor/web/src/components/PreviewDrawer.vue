<script setup lang="ts">
import { AnriAlert, AnriSelect, AnriSelector, AnriSpinner } from "anri-ui";
import { ArrowPathIcon, XMarkIcon } from "@heroicons/vue/24/outline";
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { useRouter } from "vue-router";

import { ApiError, api } from "../api/client";
import type { PreviewResult } from "../api/types";
import { pack } from "../stores/pack";
import IconButton from "./IconButton.vue";

const model = defineModel<boolean>({ default: false });

const router = useRouter();

const kind = ref<"grid" | "click" | "random">("grid");
const difficulty = ref<"" | "easy" | "medium" | "hard">("");
const tag = ref("");
const showAnswer = ref(true);
const loading = ref(false);
const error = ref("");
const result = ref<PreviewResult | null>(null);
const natural = ref({ width: 0, height: 0 });
const now = ref(Date.now());

const kindOptions = [
    { label: "Grid", value: "grid" },
    { label: "Click", value: "click" },
    { label: "随机", value: "random" },
];

const difficultyOptions = [
    { label: "默认", value: "" },
    { label: "简单", value: "easy" },
    { label: "中等", value: "medium" },
    { label: "困难", value: "hard" },
];

const tagKeys = computed(() => {
    const keys = new Set<string>();
    if (kind.value !== "click") {
        for (const image of pack.meta.grid_images) {
            for (const item of image.tags) if (item.trim()) keys.add(item.trim());
            // 作品作为伪标签参与 Grid 出题，同样列为候选。
            const work = image.work?.trim();
            if (work) keys.add(work);
        }
    }
    if (kind.value !== "grid") {
        for (const image of pack.meta.click_images) {
            for (const region of image.regions) if (region.tag.trim()) keys.add(region.tag.trim());
        }
    }
    return [...keys].sort((a, b) => a.localeCompare(b, "zh-CN"));
});

const tagOptions = computed(() => [
    { label: "随机标签", value: "" },
    ...tagKeys.value.map((key) => ({ label: key, value: key })),
]);

const tagLabel = computed(() => tag.value || "随机标签");

const gridColumns = computed(() => {
    const count = result.value?.grid?.images.length ?? 0;
    if (count <= 1) return 1;
    if (count <= 4) return 2;
    return 3;
});

const answerNumbers = computed(() => new Set(result.value?.grid?.correct_numbers ?? []));

// 预览图与题目同 TTL，expires_at 即资产失效时间。
const expired = computed(() => {
    if (!result.value) return false;
    return new Date(result.value.expires_at).getTime() <= now.value;
});

const remainingLabel = computed(() => {
    if (!result.value) return "";
    const total = Math.floor((new Date(result.value.expires_at).getTime() - now.value) / 1000);
    if (total <= 0) return "已过期";
    const min = Math.floor(total / 60);
    const sec = total % 60;
    return min > 0 ? `${min}分${String(sec).padStart(2, "0")}秒` : `${sec}秒`;
});

let requestSeq = 0;
let ticker = 0;

function startTicker(): void {
    stopTicker();
    ticker = window.setInterval(() => {
        now.value = Date.now();
    }, 1000);
}

function stopTicker(): void {
    if (ticker) {
        window.clearInterval(ticker);
        ticker = 0;
    }
}

async function generate(): Promise<void> {
    if (!pack.id) return;
    const seq = ++requestSeq;
    loading.value = true;
    error.value = "";
    try {
        const data = await api.preview(pack.id, {
            kind: kind.value,
            difficulty: difficulty.value || undefined,
            tag: tag.value || undefined,
        });
        if (seq !== requestSeq) return;
        result.value = data;
        natural.value = { width: 0, height: 0 };
        now.value = Date.now();
    } catch (err) {
        if (seq !== requestSeq) return;
        result.value = null;
        error.value = err instanceof ApiError ? err.message : (err as Error).message;
    } finally {
        if (seq === requestSeq) loading.value = false;
    }
}

function onImageLoad(event: Event): void {
    const img = event.target as HTMLImageElement;
    natural.value = { width: img.naturalWidth, height: img.naturalHeight };
}

function regionsForScale() {
    if (!result.value?.click) return [];
    return result.value.click.regions;
}

// revealSource 关闭抽屉并跳到对应视图，由 ?file= 深链定位并高亮源图。
function revealSource(view: "grid" | "click", file: string): void {
    if (!pack.id) return;
    model.value = false;
    void router.push({ name: view, params: { id: pack.id }, query: { file } });
}

watch(model, (open) => {
    if (open && pack.id) {
        now.value = Date.now();
        startTicker();
        void generate();
    } else if (!open) {
        stopTicker();
        requestSeq++;
        result.value = null;
        error.value = "";
        loading.value = false;
    }
});

watch(kind, () => {
    if (tag.value && !tagKeys.value.includes(tag.value)) {
        // 标签随题型失效，交给 tag 的 watcher 统一重新生成，避免双重请求。
        tag.value = "";
        return;
    }
    if (model.value) void generate();
});

watch(difficulty, () => {
    if (model.value) void generate();
});

watch(tag, () => {
    if (model.value) void generate();
});

onBeforeUnmount(stopTicker);
</script>

<template>
    <Transition
        enter-active-class="transition-all duration-200 ease-out"
        enter-from-class="opacity-0 translate-x-3"
        leave-active-class="transition-all duration-150 ease-in"
        leave-to-class="opacity-0 translate-x-3"
    >
        <aside
            v-if="model"
            class="fixed top-20 right-3 z-40 flex max-h-[calc(100vh-7rem)] w-[min(26rem,calc(100vw-1.5rem))] flex-col overflow-hidden rounded-2xl bg-surface/95 backdrop-blur"
            aria-label="题目预览"
        >
            <header class="flex items-center gap-2 px-4 pt-4">
                <h2 class="text-sm font-semibold">题目预览</h2>
                <div class="ml-auto flex items-center gap-1">
                    <IconButton label="换一题" :disabled="loading" @click="generate">
                        <ArrowPathIcon class="h-4 w-4" />
                    </IconButton>
                    <IconButton label="关闭预览" @click="model = false">
                        <XMarkIcon class="h-4 w-4" />
                    </IconButton>
                </div>
            </header>

            <div class="flex flex-wrap items-center gap-2 px-4 pt-2">
                <AnriSelector v-model="kind" :options="kindOptions" />
                <AnriSelector v-model="difficulty" :options="difficultyOptions" variant="text" />
            </div>

            <div class="flex items-center gap-2 px-4 pt-2">
                <AnriSelect
                    :model-value="tag"
                    :options="tagOptions"
                    align="left"
                    width-class="w-56"
                    panel-class="max-h-64 overflow-y-auto overscroll-contain"
                    @update:model-value="tag = String($event)"
                >
                    <template #trigger="{ toggle }">
                        <button
                            type="button"
                            class="flex items-center gap-1 rounded-lg bg-on-background/5 px-2 py-1 text-xs text-on-background/60 transition-colors duration-200 hover:bg-on-background/10"
                            @click="toggle"
                        >
                            标签：{{ tagLabel }}
                        </button>
                    </template>
                </AnriSelect>
                <button
                    type="button"
                    class="ml-auto rounded-lg px-2 py-1 text-xs transition-colors duration-200"
                    :class="
                        showAnswer ? 'bg-primary/10 text-primary' : 'text-on-background/50 hover:bg-on-background/5'
                    "
                    @click="showAnswer = !showAnswer"
                >
                    {{ showAnswer ? "答案已显示" : "显示答案" }}
                </button>
            </div>

            <div class="min-h-0 flex-1 overflow-y-auto px-4 pb-4 pt-3">
                <div v-if="loading" class="flex justify-center py-10">
                    <AnriSpinner />
                </div>

                <AnriAlert v-else-if="error" type="warn" title="暂时无法生成题目">
                    {{ error }}
                </AnriAlert>

                <template v-else-if="result">
                    <p class="text-sm font-medium leading-relaxed">{{ result.question }}</p>
                    <p
                        class="mt-1 text-[11px] text-on-background/40 tabular-nums"
                        :title="`到期 ${new Date(result.expires_at).toLocaleTimeString('zh-CN', { hour12: false })}`"
                    >
                        标签 {{ result.tag }} · {{ expired ? "预览已过期" : `剩余 ${remainingLabel}` }}
                    </p>

                    <AnriAlert v-if="expired" type="warn" title="预览图已失效" class="mt-3">
                        预览资产已过 TTL，图片可能加载失败，点右上角「换一题」重新生成。
                    </AnriAlert>

                    <div
                        v-if="result.grid"
                        class="mt-3 grid gap-2"
                        :style="{ gridTemplateColumns: `repeat(${gridColumns}, minmax(0, 1fr))` }"
                    >
                        <button
                            v-for="(image, index) in result.grid.images"
                            :key="image.asset_key"
                            type="button"
                            class="group relative aspect-square overflow-hidden rounded-xl bg-surface-container/60"
                            :title="`源图 ${image.file}，点击前往编辑`"
                            @click="revealSource('grid', image.file)"
                        >
                            <img
                                :src="api.previewAssetUrl(image.asset_key)"
                                alt=""
                                class="h-full w-full object-cover"
                            />
                            <span
                                v-if="showAnswer && answerNumbers.has(index + 1)"
                                class="pointer-events-none absolute inset-0 rounded-xl ring-2 ring-primary"
                                aria-hidden="true"
                            />
                            <span
                                class="pointer-events-none absolute top-1 left-1 rounded-md bg-black/45 px-1.5 text-[10px] text-white"
                                :class="{ 'bg-primary text-on-primary': showAnswer && answerNumbers.has(index + 1) }"
                            >
                                {{ index + 1 }}
                            </span>
                            <span
                                class="pointer-events-none absolute inset-x-1 bottom-1 truncate rounded-md bg-black/55 px-1.5 py-0.5 text-left text-[10px] text-white opacity-0 transition-opacity duration-200 group-hover:opacity-100"
                            >
                                {{ image.file }}
                            </span>
                        </button>
                    </div>
                    <p v-if="result.grid" class="mt-2 text-[11px] text-on-background/50">
                        正确答案：{{ result.grid.correct_numbers.join("、") || "无" }}
                    </p>

                    <button
                        v-if="result.click"
                        type="button"
                        class="group relative mt-3 block w-full overflow-hidden rounded-xl bg-surface-container/60"
                        :title="`源图 ${result.click.file}，点击前往编辑`"
                        @click="revealSource('click', result.click.file)"
                    >
                        <img
                            :src="api.previewAssetUrl(result.click.asset_key)"
                            alt=""
                            class="w-full"
                            @load="onImageLoad"
                        />
                        <template v-if="natural.width > 0">
                            <span
                                v-for="(region, index) in regionsForScale()"
                                :key="index"
                                class="pointer-events-none absolute rounded-md border-2 border-primary"
                                :class="showAnswer ? 'bg-primary/20' : 'bg-transparent'"
                                :style="{
                                    left: `${(region.x / natural.width) * 100}%`,
                                    top: `${(region.y / natural.height) * 100}%`,
                                    width: `${(region.width / natural.width) * 100}%`,
                                    height: `${(region.height / natural.height) * 100}%`,
                                }"
                                aria-hidden="true"
                            />
                        </template>
                    </button>
                    <p v-if="result.click" class="mt-2 text-[11px] text-on-background/50">
                        源图 {{ result.click.file }} · 需点击 {{ result.click.required }} 个区域{{
                            showAnswer ? `（共 ${result.click.regions.length} 个匹配区域）` : ""
                        }}
                    </p>
                </template>

                <div v-else class="empty-state py-8">点右上角刷新生成题目</div>
            </div>
        </aside>
    </Transition>
</template>
