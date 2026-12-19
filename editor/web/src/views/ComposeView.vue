<script setup lang="ts">
import { AnriAlert, AnriButton, AnriInput, AnriSelector, AnriSpinner, AnriSwitch } from "anri-ui";
import { ArrowDownTrayIcon, ArrowPathIcon, ClipboardDocumentIcon } from "@heroicons/vue/24/outline";
import { computed, onBeforeUnmount, onMounted, reactive, ref } from "vue";
import { useRouter } from "vue-router";

import { ApiError, api } from "../api/client";
import type {
    GridFit,
    GridFormat,
    GridGenerateRequest,
    GridGenerateResult,
    GridGenerateTile,
    GridLabelPosition,
} from "../api/types";
import { type ChallengeTarget, emptyTarget, targetRequest } from "../composables/challengeTarget";
import CompactSelect from "../components/CompactSelect.vue";
import FieldRow from "../components/FieldRow.vue";
import IconButton from "../components/IconButton.vue";
import TargetFields from "../components/TargetFields.vue";
import { openPack, pack } from "../stores/pack";
import { notify } from "../stores/ui";

const props = defineProps<{ id: string }>();

const router = useRouter();

type PickRole = "correct" | "distractor";
type SourceMode = "random" | "manual";

const sourceMode = ref<SourceMode>("random");
const target = ref<ChallengeTarget>(emptyTarget());
const difficulty = ref("");
const manual = reactive({ imageCount: "", correctCount: "", seed: "", shuffle: true });
const layout = reactive({
    rows: "",
    columns: "",
    tileWidth: "160",
    tileHeight: "160",
    tileRadius: "0",
    gap: "8",
    padding: "8",
    fit: "cover" as GridFit,
});
const labels = reactive({
    show: true,
    scale: "",
    position: "top_left" as GridLabelPosition,
    color: "#ffffff",
    background: "#000000bf",
});
const output = reactive({
    format: "webp" as GridFormat,
    quality: "80",
    background: "#f2f2f2",
    renderer: true,
});

const picks = reactive(new Map<string, PickRole>());
const pickTarget = ref("");

const loading = ref(false);
const error = ref("");
const result = ref<GridGenerateResult | null>(null);
const showAnswer = ref(true);
const now = ref(Date.now());
let lastRequest: GridGenerateRequest | null = null;

const sourceOptions = [
    { label: "随机选图", value: "random" },
    { label: "手动选图", value: "manual" },
];
const difficultyOptions = [
    { label: "跟随服务", value: "" },
    { label: "简单", value: "easy" },
    { label: "中等", value: "medium" },
    { label: "困难", value: "hard" },
];
const fitOptions = [
    { label: "裁切填满", value: "cover" },
    { label: "完整显示", value: "contain" },
    { label: "拉伸", value: "stretch" },
];
const positionOptions = [
    { label: "左上", value: "top_left" },
    { label: "右上", value: "top_right" },
    { label: "左下", value: "bottom_left" },
    { label: "右下", value: "bottom_right" },
    { label: "居中", value: "center" },
];
const formatOptions = [
    { label: "WebP", value: "webp" },
    { label: "PNG", value: "png" },
    { label: "JPEG", value: "jpeg" },
];
const formatNames: Record<string, string> = {
    "image/webp": "WebP",
    "image/png": "PNG",
    "image/jpeg": "JPEG",
};

const fileVersion = computed(() => {
    const map = new Map<string, string>();
    for (const file of pack.files) map.set(file.name, String(new Date(file.updated_at).getTime()));
    return map;
});

const pickTargetOptions = computed(() => {
    const values = new Set<string>();
    for (const image of pack.meta.grid_images) {
        for (const tag of image.tags) {
            const name = tag.trim();
            if (name) values.add(name);
        }
        if (image.work?.trim()) values.add(image.work.trim());
        if (image.character?.trim()) values.add(image.character.trim());
    }
    return [
        { value: "", label: "自动推导" },
        ...[...values].sort((a, b) => a.localeCompare(b, "zh-CN")).map((value) => ({ value, label: value })),
    ];
});

const expired = computed(() => (result.value ? new Date(result.value.expires_at).getTime() <= now.value : false));

const remainingLabel = computed(() => {
    if (!result.value) return "";
    const total = Math.max(0, Math.floor((new Date(result.value.expires_at).getTime() - now.value) / 1000));
    const min = Math.floor(total / 60);
    const sec = total % 60;
    return min > 0 ? `${min}分${String(sec).padStart(2, "0")}秒` : `${sec}秒`;
});

const formatLabel = computed(() => {
    const type = result.value?.content_type ?? "";
    return formatNames[type] ?? type;
});

const downloadName = computed(() => {
    const current = result.value;
    if (!current) return "";
    const ext = current.content_type === "image/jpeg" ? "jpg" : current.content_type.slice(6);
    return `${props.id}-${sanitizeFilePart(current.tag)}-${current.seed}.${ext}`;
});

/** 下载文件名里不能出现路径分隔符与 Windows 保留字符。 */
function sanitizeFilePart(raw: string): string {
    const cleaned = raw.replace(/[<>:"/\\|?*\s]+/g, "_").replace(/^\.+/, "").slice(0, 60);
    return cleaned || "grid";
}

let ticker = 0;
let requestSeq = 0;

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

function num(raw: string): number {
    const value = Number.parseInt(raw, 10);
    return Number.isNaN(value) ? 0 : value;
}

/** 颜色选择器只支持六位十六进制，原有的透明度后缀在换色时保留。 */
function applyColor(current: string, picked: string): string {
    return current.length === 9 ? picked + current.slice(7) : picked;
}

function imageIdOf(file: string): string {
    return `${pack.id}:${file.replace(/\.[^.]+$/, "")}`;
}

function cyclePick(file: string): void {
    const current = picks.get(file);
    if (current === undefined) picks.set(file, "correct");
    else if (current === "correct") picks.set(file, "distractor");
    else picks.delete(file);
}

function pickHint(file: string): string {
    const role = picks.get(file);
    return role === "correct" ? "正确图" : role === "distractor" ? "干扰图" : "";
}

function buildRequest(): GridGenerateRequest | null {
    const seed = manual.seed.trim();
    if (seed && !/^-?\d+$/.test(seed)) {
        notify("种子必须是整数");
        return null;
    }
    const base: GridGenerateRequest = {
        rows: num(layout.rows),
        columns: num(layout.columns),
        tile_width: num(layout.tileWidth),
        tile_height: num(layout.tileHeight),
        tile_radius: num(layout.tileRadius),
        gap: num(layout.gap),
        padding: num(layout.padding),
        fit: layout.fit,
        show_labels: labels.show,
        label_scale: num(labels.scale),
        label_position: labels.position,
        label_color: labels.color,
        label_background: labels.background,
        format: output.format,
        quality: num(output.quality),
        background: output.background,
        apply_renderer: output.renderer,
    };
    if (sourceMode.value === "manual") {
        const selected = pack.meta.grid_images.filter((image) => picks.has(image.file));
        const correct = selected.filter((image) => picks.get(image.file) === "correct");
        if (selected.length === 0) {
            notify("手动选图：点击缩略图标记图片，再点一次在正确图与干扰图之间切换");
            return null;
        }
        if (correct.length === 0) {
            notify("手动选图：至少需要一张正确图");
            return null;
        }
        return {
            ...base,
            tag: pickTarget.value || undefined,
            shuffle: false,
            image_ids: selected.map((image) => imageIdOf(image.file)),
            correct_image_ids: correct.map((image) => imageIdOf(image.file)),
        };
    }
    return {
        ...base,
        ...targetRequest(target.value),
        difficulty: difficulty.value || undefined,
        image_count: num(manual.imageCount),
        correct_count: num(manual.correctCount),
        shuffle: manual.shuffle,
        seed: seed ? Number(seed) : undefined,
    };
}

async function generate(): Promise<void> {
    if (!pack.id) return;
    const body = buildRequest();
    if (!body) return;
    const seq = ++requestSeq;
    loading.value = true;
    error.value = "";
    try {
        const data = await api.compose(pack.id, body);
        if (seq !== requestSeq) return;
        result.value = data;
        lastRequest = body;
        now.value = Date.now();
        startTicker();
    } catch (err) {
        if (seq !== requestSeq) return;
        result.value = null;
        error.value = err instanceof ApiError ? err.message : (err as Error).message;
    } finally {
        if (seq === requestSeq) loading.value = false;
    }
}

function reshuffle(): void {
    manual.seed = "";
    void generate();
}

function pinSeed(): void {
    if (!result.value) return;
    manual.seed = String(result.value.seed);
    notify(`已固定种子 ${result.value.seed}，再次生成得到同一张图`);
}

async function copyRequest(): Promise<void> {
    if (!lastRequest) return;
    try {
        await navigator.clipboard.writeText(JSON.stringify(lastRequest, null, 4));
        notify("已复制 /grid/generate 请求体");
    } catch {
        notify("复制失败：浏览器未授予剪贴板权限");
    }
}

function tileStyle(tile: GridGenerateTile): Record<string, string> {
    const current = result.value;
    if (!current) return {};
    return {
        left: `${(tile.x / current.width) * 100}%`,
        top: `${(tile.y / current.height) * 100}%`,
        width: `${(tile.width / current.width) * 100}%`,
        height: `${(tile.height / current.height) * 100}%`,
    };
}

function describeTile(tile: GridGenerateTile): string {
    return [tile.work, tile.character, ...tile.tags].filter(Boolean).join(" · ");
}

function revealSource(file: string): void {
    if (!pack.id) return;
    void router.push({ name: "grid", params: { id: pack.id }, query: { file } });
}

onMounted(async () => {
    if (pack.id !== props.id) {
        const ok = await openPack(props.id);
        if (!ok) return;
    }
    void generate();
});

onBeforeUnmount(() => {
    requestSeq++;
    stopTicker();
});
</script>

<template>
    <div v-if="pack.id === props.id" class="space-y-6">
        <div class="flex flex-wrap items-baseline gap-3">
            <h1 class="text-2xl font-bold tracking-tight">合成网格图</h1>
            <span class="text-xs text-on-background/45">参数与 /grid/generate 一致，可直接复制请求体</span>
        </div>

        <div class="grid gap-8 xl:grid-cols-[340px_minmax(0,1fr)]">
            <form
                class="space-y-7 xl:sticky xl:top-24 xl:max-h-[calc(100vh-7rem)] xl:self-start xl:overflow-y-auto xl:pr-2"
                @submit.prevent="generate"
            >
                <section class="space-y-4">
                    <h2 class="text-sm font-medium text-on-background/50">出题</h2>
                    <AnriSelector
                        :model-value="sourceMode"
                        :options="sourceOptions"
                        variant="text"
                        @update:model-value="sourceMode = $event as SourceMode"
                    />

                    <TargetFields v-if="sourceMode === 'random'" v-model="target" kind="grid" />
                    <template v-else>
                        <p class="text-xs leading-relaxed text-on-background/55">
                            点击缩略图标记为正确图，再点一次改为干扰图，第三次点击取消。
                        </p>
                        <div class="max-h-72 overflow-y-auto rounded-xl">
                            <div class="grid grid-cols-5 gap-2 sm:grid-cols-6">
                                <button
                                    v-for="image in pack.meta.grid_images"
                                    :key="image.file"
                                    type="button"
                                    class="relative aspect-square overflow-hidden rounded-xl bg-surface/60 ring-2 transition-shadow duration-200"
                                    :class="
                                        picks.get(image.file) === 'correct'
                                            ? 'ring-primary'
                                            : picks.get(image.file) === 'distractor'
                                              ? 'ring-on-background/30'
                                              : 'ring-transparent hover:ring-on-background/15'
                                    "
                                    :title="image.file"
                                    @click="cyclePick(image.file)"
                                >
                                    <img
                                        :src="api.fileUrl(props.id, image.file, 96, fileVersion.get(image.file))"
                                        alt=""
                                        class="h-full w-full object-cover"
                                        loading="lazy"
                                    />
                                    <span
                                        v-if="pickHint(image.file)"
                                        class="absolute inset-x-0 bottom-0 bg-black/60 py-0.5 text-center text-[10px] text-white"
                                    >
                                        {{ pickHint(image.file) }}
                                    </span>
                                </button>
                            </div>
                        </div>
                        <CompactSelect
                            :model-value="pickTarget"
                            :options="pickTargetOptions"
                            label="目标"
                            @update:model-value="pickTarget = $event"
                        />
                    </template>

                    <CompactSelect
                        :model-value="difficulty"
                        :options="difficultyOptions"
                        label="难度"
                        @update:model-value="difficulty = $event"
                    />
                    <div v-if="sourceMode === 'random'" class="grid grid-cols-2 gap-3">
                        <FieldRow label="图片数" hint="留空取包设置">
                            <AnriInput
                                :model-value="manual.imageCount"
                                type="number"
                                size="sm"
                                min="1"
                                @update:model-value="manual.imageCount = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="正确数" hint="留空取包区间">
                            <AnriInput
                                :model-value="manual.correctCount"
                                type="number"
                                size="sm"
                                min="1"
                                @update:model-value="manual.correctCount = String($event)"
                            />
                        </FieldRow>
                    </div>
                    <div v-if="sourceMode === 'random'" class="grid grid-cols-2 gap-3">
                        <FieldRow label="种子" hint="留空每次随机">
                            <AnriInput
                                :model-value="manual.seed"
                                inputmode="numeric"
                                size="sm"
                                @update:model-value="manual.seed = String($event)"
                            />
                        </FieldRow>
                        <div>
                            <div class="field-label flex items-center gap-2">
                                打乱
                                <span class="ml-auto text-[11px] text-on-background/35">正确图排在前面时关闭</span>
                            </div>
                            <AnriSwitch
                                :model-value="manual.shuffle"
                                @update:model-value="manual.shuffle = Boolean($event)"
                            />
                        </div>
                    </div>
                </section>

                <section class="space-y-4">
                    <h2 class="text-sm font-medium text-on-background/50">布局</h2>
                    <div class="grid grid-cols-2 gap-3">
                        <FieldRow label="行" hint="留空自动">
                            <AnriInput
                                :model-value="layout.rows"
                                type="number"
                                size="sm"
                                min="0"
                                @update:model-value="layout.rows = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="列" hint="留空自动">
                            <AnriInput
                                :model-value="layout.columns"
                                type="number"
                                size="sm"
                                min="0"
                                @update:model-value="layout.columns = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="图块宽">
                            <AnriInput
                                :model-value="layout.tileWidth"
                                type="number"
                                size="sm"
                                min="16"
                                @update:model-value="layout.tileWidth = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="图块高">
                            <AnriInput
                                :model-value="layout.tileHeight"
                                type="number"
                                size="sm"
                                min="16"
                                @update:model-value="layout.tileHeight = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="圆角">
                            <AnriInput
                                :model-value="layout.tileRadius"
                                type="number"
                                size="sm"
                                min="0"
                                @update:model-value="layout.tileRadius = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="填充方式">
                            <CompactSelect
                                :model-value="layout.fit"
                                :options="fitOptions"
                                @update:model-value="layout.fit = $event as GridFit"
                            />
                        </FieldRow>
                        <FieldRow label="图块间距">
                            <AnriInput
                                :model-value="layout.gap"
                                type="number"
                                size="sm"
                                min="0"
                                @update:model-value="layout.gap = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="外边距">
                            <AnriInput
                                :model-value="layout.padding"
                                type="number"
                                size="sm"
                                min="0"
                                @update:model-value="layout.padding = String($event)"
                            />
                        </FieldRow>
                    </div>
                </section>

                <section class="space-y-4">
                    <h2 class="text-sm font-medium text-on-background/50">编号</h2>
                    <label class="flex cursor-pointer items-center gap-2 text-xs text-on-background/70">
                        <AnriSwitch
                            :model-value="labels.show"
                            size="sm"
                            @update:model-value="labels.show = Boolean($event)"
                        />
                        在图块上绘制编号
                    </label>
                    <div class="grid grid-cols-2 gap-3">
                        <FieldRow label="缩放" hint="留空自动">
                            <AnriInput
                                :model-value="labels.scale"
                                type="number"
                                size="sm"
                                min="0"
                                @update:model-value="labels.scale = String($event)"
                            />
                        </FieldRow>
                        <FieldRow label="位置">
                            <CompactSelect
                                :model-value="labels.position"
                                :options="positionOptions"
                                @update:model-value="labels.position = $event as GridLabelPosition"
                            />
                        </FieldRow>
                    </div>
                    <div class="grid grid-cols-2 gap-3">
                        <FieldRow label="文字颜色">
                            <div class="flex items-center gap-2">
                                <input
                                    type="color"
                                    :value="labels.color.slice(0, 7)"
                                    class="h-9 w-12 cursor-pointer rounded-xl border-2 border-transparent bg-on-background/5"
                                    @input="labels.color = applyColor(labels.color, ($event.target as HTMLInputElement).value)"
                                />
                                <AnriInput
                                    :model-value="labels.color"
                                    size="sm"
                                    @update:model-value="labels.color = String($event)"
                                />
                            </div>
                        </FieldRow>
                        <FieldRow label="底色">
                            <div class="flex items-center gap-2">
                                <input
                                    type="color"
                                    :value="labels.background.slice(0, 7)"
                                    class="h-9 w-12 cursor-pointer rounded-xl border-2 border-transparent bg-on-background/5"
                                    @input="
                                        labels.background = applyColor(labels.background, ($event.target as HTMLInputElement).value)
                                    "
                                />
                                <AnriInput
                                    :model-value="labels.background"
                                    size="sm"
                                    @update:model-value="labels.background = String($event)"
                                />
                            </div>
                        </FieldRow>
                    </div>
                </section>

                <section class="space-y-4">
                    <h2 class="text-sm font-medium text-on-background/50">输出</h2>
                    <div class="grid grid-cols-2 gap-3">
                        <FieldRow label="格式">
                            <CompactSelect
                                :model-value="output.format"
                                :options="formatOptions"
                                @update:model-value="output.format = $event as GridFormat"
                            />
                        </FieldRow>
                        <FieldRow label="质量" hint="PNG 无损时忽略">
                            <AnriInput
                                :model-value="output.quality"
                                type="number"
                                size="sm"
                                min="1"
                                max="100"
                                @update:model-value="output.quality = String($event)"
                            />
                        </FieldRow>
                    </div>
                    <FieldRow label="背景颜色">
                        <div class="flex items-center gap-2">
                            <input
                                type="color"
                                :value="output.background.slice(0, 7)"
                                class="h-9 w-12 cursor-pointer rounded-xl border-2 border-transparent bg-on-background/5"
                                @input="output.background = applyColor(output.background, ($event.target as HTMLInputElement).value)"
                            />
                            <AnriInput
                                :model-value="output.background"
                                size="sm"
                                placeholder="#RRGGBB 或 transparent"
                                @update:model-value="output.background = String($event)"
                            />
                        </div>
                    </FieldRow>
                    <label class="flex cursor-pointer items-center gap-2 text-xs text-on-background/70">
                        <AnriSwitch
                            :model-value="output.renderer"
                            size="sm"
                            @update:model-value="output.renderer = Boolean($event)"
                        />
                        应用渲染管线（噪声等干扰，取决于服务配置）
                    </label>
                </section>

                <AnriButton type="submit" block :loading="loading">生成</AnriButton>
            </form>

            <section class="min-w-0">
                <div v-if="loading" class="flex justify-center py-20">
                    <AnriSpinner />
                </div>
                <AnriAlert v-else-if="error" type="warn" title="无法合成">{{ error }}</AnriAlert>

                <template v-else-if="result">
                    <div class="flex flex-wrap items-start gap-3">
                        <div class="min-w-0 flex-1 basis-60">
                            <p class="text-sm font-medium leading-relaxed">{{ result.question }}</p>
                            <p
                                class="code-text mt-1"
                                :title="`到期 ${new Date(result.expires_at).toLocaleTimeString('zh-CN', { hour12: false })}`"
                            >
                                {{ result.width }}×{{ result.height }} · {{ formatLabel }} · {{
                                    expired ? "预览已过期" : `剩余 ${remainingLabel}`
                                }}
                            </p>
                        </div>
                        <div class="flex flex-wrap items-center gap-1">
                            <button
                                type="button"
                                class="rounded-lg px-2 py-1 text-xs text-on-background/55 transition-colors duration-200 hover:bg-on-background/5 hover:text-on-background"
                                title="把本次种子填入表单，再次生成得到同一张图"
                                @click="pinSeed"
                            >
                                种子 {{ result.seed }}
                            </button>
                            <IconButton label="换一批图片" :disabled="loading" @click="reshuffle">
                                <ArrowPathIcon class="h-4 w-4" />
                            </IconButton>
                            <IconButton label="复制请求体" @click="copyRequest">
                                <ClipboardDocumentIcon class="h-4 w-4" />
                            </IconButton>
                            <AnriButton :href="result.asset_url" :download="downloadName" variant="soft" size="sm">
                                <template #icon><ArrowDownTrayIcon class="h-4 w-4" /></template>
                                下载
                            </AnriButton>
                        </div>
                    </div>

                    <AnriAlert v-if="expired" type="warn" title="图片已失效" class="mt-3">
                        合成结果已过 TTL，点右上角重新生成。
                    </AnriAlert>

                    <div class="mt-4 inline-block max-w-full rounded-2xl bg-surface/60 p-2">
                        <div class="relative">
                            <img
                                :src="result.asset_url"
                                alt=""
                                class="block max-w-full"
                                :style="{ width: `${result.width * 2}px` }"
                            />
                            <button
                                v-for="tile in result.tiles"
                                :key="tile.number"
                                type="button"
                                class="absolute rounded-lg transition-colors duration-200 hover:bg-primary/10"
                                :class="showAnswer && tile.correct ? 'ring-inset ring-2 ring-primary' : ''"
                                :style="tileStyle(tile)"
                                :title="`${tile.number} · ${tile.file}，点击前往编辑`"
                                @click="revealSource(tile.file)"
                            />
                        </div>
                    </div>

                    <div class="mt-3 flex items-center gap-2">
                        <button
                            type="button"
                            class="rounded-lg px-2 py-1 text-xs transition-colors duration-200"
                            :class="
                                showAnswer ? 'bg-primary/10 text-primary' : 'text-on-background/50 hover:bg-on-background/5'
                            "
                            @click="showAnswer = !showAnswer"
                        >
                            {{ showAnswer ? "答案已显示" : "显示答案" }}
                        </button>
                        <span v-if="showAnswer" class="text-xs text-on-background/55">
                            正确答案：{{ result.tags.join("、") }} → 第 {{ result.tiles.filter((tile) => tile.correct).map((tile) => tile.number).join("、") }} 张
                        </span>
                    </div>

                    <ul class="mt-4 grid gap-2 sm:grid-cols-2">
                        <li
                            v-for="tile in result.tiles"
                            :key="tile.number"
                            class="flex items-center gap-3 rounded-xl bg-on-background/5 px-2 py-1.5 transition-shadow duration-200"
                            :class="showAnswer && tile.correct ? 'ring-2 ring-primary/40' : ''"
                        >
                            <span class="w-5 text-center text-sm font-semibold tabular-nums">{{ tile.number }}</span>
                            <img
                                :src="api.fileUrl(props.id, tile.file, 64, fileVersion.get(tile.file))"
                                alt=""
                                class="h-10 w-10 shrink-0 rounded-lg object-cover"
                                loading="lazy"
                            />
                            <button type="button" class="min-w-0 flex-1 text-left" @click="revealSource(tile.file)">
                                <span class="block truncate text-xs text-on-background/80">{{ tile.file }}</span>
                                <span class="block truncate text-[11px] text-on-background/45">
                                    {{ describeTile(tile) }}
                                </span>
                            </button>
                        </li>
                    </ul>
                </template>

                <div v-else class="empty-state">设置好参数后点「生成」</div>
            </section>
        </div>
    </div>

    <div v-else class="empty-state">正在打开素材包 {{ props.id }}…</div>
</template>
