<script setup lang="ts">
import { AnriInput } from "anri-ui";
import { computed, onMounted } from "vue";

import { useTagIndex } from "../composables/useTagIndex";
import { mutate, openPack, pack } from "../stores/pack";
import { notify } from "../stores/ui";

const props = defineProps<{ id: string }>();

const index = useTagIndex(() => pack.meta);

const sampleTag = computed(() => index.definedKeys.value[0] ?? "示例标签");
const gridQuestionPreview = computed(() => (pack.meta.grid?.question ?? "").replaceAll("{tag}", sampleTag.value));
const clickQuestionPreview = computed(() => {
    const template = pack.meta.click?.question ?? "";
    const count = pack.meta.click?.count ?? 0;
    return template.replaceAll("{count}", count > 0 ? String(count) : "所有").replaceAll("{tag}", sampleTag.value);
});

const issuesFor = (prefix: string) => pack.issues.filter((issue) => issue.scope.startsWith(prefix));

onMounted(async () => {
    if (pack.id !== props.id) {
        const ok = await openPack(props.id);
        if (!ok) notify("无法打开素材包");
    }
});

function setText(field: "pack_name" | "author" | "version" | "description", value: string | number): void {
    mutate((meta) => {
        meta[field] = String(value);
    }, `field:${field}`);
}

function parseIntInput(raw: string | number): number {
    return Number.parseInt(String(raw), 10);
}

function setGridSize(raw: string | number): void {
    const value = parseIntInput(raw);
    if (Number.isNaN(value)) return;
    mutate((meta) => {
        const grid = meta.grid;
        if (!grid) return;
        const size = Math.min(36, Math.max(4, value));
        grid.size = size;
        if (grid.correct_max >= size) grid.correct_max = size - 1;
        if (grid.correct_min > grid.correct_max) grid.correct_min = grid.correct_max;
    });
}

function setGridMin(raw: string | number): void {
    const value = parseIntInput(raw);
    if (Number.isNaN(value)) return;
    mutate((meta) => {
        const grid = meta.grid;
        if (!grid) return;
        const min = Math.min(Math.max(1, grid.size - 1), Math.max(1, value));
        grid.correct_min = min;
        if (grid.correct_max < min) grid.correct_max = min;
    });
}

function setGridMax(raw: string | number): void {
    const value = parseIntInput(raw);
    if (Number.isNaN(value)) return;
    mutate((meta) => {
        const grid = meta.grid;
        if (!grid) return;
        const max = Math.min(Math.max(1, grid.size - 1), Math.max(1, value));
        grid.correct_max = max;
        if (grid.correct_min > max) grid.correct_min = max;
    });
}

function setClickCount(raw: string | number): void {
    const value = parseIntInput(raw);
    if (Number.isNaN(value)) return;
    mutate((meta) => {
        if (meta.click) meta.click.count = Math.min(99, Math.max(0, value));
    });
}

function setQuestion(side: "grid" | "click", value: string | number): void {
    mutate((meta) => {
        const config = meta[side];
        if (config) config.question = String(value);
    }, `field:${side}.question`);
}
</script>

<template>
    <div v-if="pack.id === props.id" class="space-y-10">
        <h1 class="text-2xl font-bold tracking-tight">素材包设置</h1>

        <section class="space-y-4">
            <h2 class="text-sm font-medium text-on-background/50">基本信息</h2>
            <div>
                <label class="field-label" for="field-pack-name">包名</label>
                <AnriInput
                    id="field-pack-name"
                    :model-value="pack.meta.pack_name"
                    placeholder="例如：GalGame 角色包"
                    @update:model-value="setText('pack_name', $event)"
                />
                <p v-for="issue in issuesFor('pack_name')" :key="issue.code" class="mt-1 text-xs text-primary">
                    {{ issue.message }}
                </p>
            </div>
            <div class="grid gap-4 sm:grid-cols-2">
                <div>
                    <label class="field-label" for="field-author">作者</label>
                    <AnriInput
                        id="field-author"
                        :model-value="pack.meta.author ?? ''"
                        @update:model-value="setText('author', $event)"
                    />
                </div>
                <div>
                    <label class="field-label" for="field-version">版本</label>
                    <AnriInput
                        id="field-version"
                        :model-value="pack.meta.version ?? ''"
                        @update:model-value="setText('version', $event)"
                    />
                </div>
            </div>
            <div>
                <label class="field-label" for="field-description">描述</label>
                <textarea
                    id="field-description"
                    :value="pack.meta.description ?? ''"
                    rows="3"
                    placeholder="简单描述这个素材包的内容"
                    class="w-full resize-y rounded-xl border-2 border-transparent bg-surface/50 px-4 py-2 text-sm leading-relaxed text-on-background outline-none transition-colors duration-200 placeholder:text-on-background/30 focus:bg-on-background/10"
                    @input="setText('description', ($event.target as HTMLTextAreaElement).value)"
                />
            </div>
        </section>

        <section class="space-y-4">
            <h2 class="text-sm font-medium text-on-background/50">Grid 挑战</h2>
            <div class="grid gap-4 sm:grid-cols-3">
                <div>
                    <label class="field-label" for="field-grid-size">图片数</label>
                    <AnriInput
                        id="field-grid-size"
                        type="number"
                        :model-value="pack.meta.grid?.size ?? 9"
                        @update:model-value="setGridSize"
                    />
                    <p v-for="issue in issuesFor('grid.size')" :key="issue.code" class="mt-1 text-xs text-primary">
                        {{ issue.message }}
                    </p>
                </div>
                <div>
                    <label class="field-label" for="field-grid-min">最少正确数</label>
                    <AnriInput
                        id="field-grid-min"
                        type="number"
                        :model-value="pack.meta.grid?.correct_min ?? 2"
                        @update:model-value="setGridMin"
                    />
                    <p
                        v-for="issue in issuesFor('grid.correct_min')"
                        :key="issue.code"
                        class="mt-1 text-xs text-primary"
                    >
                        {{ issue.message }}
                    </p>
                </div>
                <div>
                    <label class="field-label" for="field-grid-max">最多正确数</label>
                    <AnriInput
                        id="field-grid-max"
                        type="number"
                        :model-value="pack.meta.grid?.correct_max ?? 4"
                        @update:model-value="setGridMax"
                    />
                    <p
                        v-for="issue in issuesFor('grid.correct_max')"
                        :key="issue.code"
                        class="mt-1 text-xs text-primary"
                    >
                        {{ issue.message }}
                    </p>
                </div>
            </div>
            <div>
                <label class="field-label" for="field-grid-question">问题模板 · {tag} 替换为标签显示名</label>
                <AnriInput
                    id="field-grid-question"
                    :model-value="pack.meta.grid?.question ?? ''"
                    placeholder="请选出所有「{tag}」"
                    @update:model-value="setQuestion('grid', $event)"
                />
                <p class="mt-2 text-xs text-on-background/45">预览：{{ gridQuestionPreview || "（空）" }}</p>
                <p v-for="issue in issuesFor('grid.question')" :key="issue.code" class="mt-1 text-xs text-primary">
                    {{ issue.message }}
                </p>
            </div>
        </section>

        <section class="space-y-4">
            <h2 class="text-sm font-medium text-on-background/50">Click 挑战</h2>
            <div class="sm:w-48">
                <label class="field-label" for="field-click-count">需点击数量 · 0 表示全部</label>
                <AnriInput
                    id="field-click-count"
                    type="number"
                    :model-value="pack.meta.click?.count ?? 0"
                    @update:model-value="setClickCount"
                />
                <p v-for="issue in issuesFor('click.count')" :key="issue.code" class="mt-1 text-xs text-primary">
                    {{ issue.message }}
                </p>
            </div>
            <div>
                <label class="field-label" for="field-click-question">问题模板 · {count} 替换为需点击数量</label>
                <AnriInput
                    id="field-click-question"
                    :model-value="pack.meta.click?.question ?? ''"
                    placeholder="请点击图中{count}「{tag}」"
                    @update:model-value="setQuestion('click', $event)"
                />
                <p class="mt-2 text-xs text-on-background/45">预览：{{ clickQuestionPreview || "（空）" }}</p>
                <p v-for="issue in issuesFor('click.question')" :key="issue.code" class="mt-1 text-xs text-primary">
                    {{ issue.message }}
                </p>
            </div>
        </section>
    </div>

    <div v-else class="empty-state">正在打开素材包 {{ props.id }}…</div>
</template>
