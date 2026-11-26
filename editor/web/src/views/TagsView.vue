<script setup lang="ts">
import { AnriAlert, AnriButton, AnriDialog, AnriInput } from "anri-ui";
import { FunnelIcon, PlusIcon, TrashIcon } from "@heroicons/vue/24/outline";
import { computed, onMounted, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { api } from "../api/client";
import type { TagUsage } from "../composables/useTagIndex";
import { useTagIndex } from "../composables/useTagIndex";
import TagChipsInput from "../components/TagChipsInput.vue";
import { mutate, openPack, pack } from "../stores/pack";
import { askConfirm, notify } from "../stores/ui";

const props = defineProps<{ id: string }>();
const route = useRoute();
const router = useRouter();
const index = useTagIndex(() => pack.meta);

const search = ref("");
const unusedOnly = ref(false);
const sortByUsage = ref(false);
const activeKey = ref("");

const addOpen = ref(false);
const addKey = ref("");
const addError = ref("");

const renameOpen = ref(false);
const renameKey = ref("");
const renameError = ref("");

const fileVersion = computed(() => {
    const map = new Map<string, string>();
    for (const file of pack.files) map.set(file.name, String(new Date(file.updated_at).getTime()));
    return map;
});

const active = computed<TagUsage | null>(() => {
    if (!activeKey.value) return null;
    return index.map.value.get(activeKey.value) ?? null;
});

const visibleTags = computed(() => {
    let list = [...index.usages.value];
    if (unusedOnly.value) list = list.filter((usage) => usage.unused);
    const query = search.value.trim().toLowerCase();
    if (query) list = list.filter((usage) => usage.key.toLowerCase().includes(query));
    if (sortByUsage.value) {
        list.sort((a, b) => {
            const diff = weight(b) - weight(a);
            return diff !== 0 ? diff : a.key < b.key ? -1 : 1;
        });
    }
    return list;
});

const activeDefined = computed(() => Boolean(active.value?.defined));
const activeUsageCount = computed(() => {
    const usage = active.value;
    if (!usage) return 0;
    return usage.gridCount + usage.clickCount + usage.similarCount;
});

const renameImpact = computed(() => {
    const key = active.value?.key;
    if (!key) return { files: 0, regions: 0, similar: 0 };
    let files = 0;
    let regions = 0;
    for (const image of pack.meta.grid_images) {
        if (image.tags.includes(key)) files += 1;
    }
    for (const image of pack.meta.click_images) {
        for (const region of image.regions) if (region.tag === key) regions += 1;
    }
    let similar = 0;
    for (const def of Object.values(pack.meta.tag_defs)) if (def.similar.includes(key)) similar += 1;
    return { files, regions, similar };
});

/** 当前标签的校验问题。 */
const activeIssues = computed(() => {
    const key = active.value?.key;
    if (!key) return [];
    const scope = `tag_defs[${key}]`;
    return pack.issues.filter((issue) => issue.scope === scope);
});

const similarSuggestions = computed(() => index.definedKeys.value.filter((key) => key !== active.value?.key));

function weight(usage: TagUsage): number {
    return usage.gridCount + usage.clickCount + usage.similarCount;
}

function summary(usage: TagUsage): string {
    const parts: string[] = [];
    if (usage.gridCount) parts.push(`Grid ${usage.gridCount}`);
    if (usage.clickCount) parts.push(`Click ${usage.clickCount}`);
    if (usage.similarCount) parts.push(`Similar ${usage.similarCount}`);
    return parts.length ? parts.join(" · ") : "无引用";
}

function describe(key: string): string {
    const usage = index.map.value.get(key);
    return usage ? summary(usage) : "";
}

function select(key: string): void {
    activeKey.value = key;
    void router.replace({ name: "tags", params: { id: props.id }, query: key ? { tag: key } : {} });
}

watch(
    () => route.query.tag,
    (tag) => {
        if (typeof tag === "string" && tag) activeKey.value = tag;
    },
    { immediate: true },
);

watch(
    () => index.usages.value,
    (list) => {
        if (activeKey.value && !list.some((usage) => usage.key === activeKey.value)) {
            activeKey.value = list.find((usage) => usage.defined)?.key ?? list[0]?.key ?? "";
        }
    },
);

onMounted(async () => {
    if (pack.id !== props.id) await openPack(props.id);
    if (!activeKey.value) {
        activeKey.value = index.usages.value.find((usage) => usage.defined)?.key ?? index.usages.value[0]?.key ?? "";
    }
});

function renameKeyOf(name: string): void {
    const current = active.value;
    if (!current) return;
    const oldKey = current.key;
    mutate((meta) => {
        const def = meta.tag_defs[oldKey];
        if (!def) return;
        delete meta.tag_defs[oldKey];
        meta.tag_defs[name] = { name: def.name === oldKey ? name : def.name, similar: [...def.similar] };
        for (const image of meta.grid_images) {
            image.tags = image.tags.map((tag) => (tag === oldKey ? name : tag));
        }
        for (const image of meta.click_images) {
            for (const region of image.regions) {
                if (region.tag === oldKey) region.tag = name;
            }
        }
        for (const item of Object.values(meta.tag_defs)) {
            item.similar = [...new Set(item.similar.map((tag) => (tag === oldKey ? name : tag)))];
        }
    });
    activeKey.value = name;
    void router.replace({ name: "tags", params: { id: props.id }, query: { tag: name } });
}

function setDisplayName(value: string): void {
    if (!active.value) return;
    const key = active.value.key;
    mutate((meta) => {
        const def = meta.tag_defs[key];
        if (def) def.name = value;
    }, `tag-name:${key}`);
}

function setSimilar(value: string[]): void {
    if (!active.value) return;
    const key = active.value.key;
    mutate((meta) => {
        const def = meta.tag_defs[key];
        if (def) def.similar = value;
    });
}

function defineDangling(): void {
    if (!active.value) return;
    const key = active.value.key;
    mutate((meta) => {
        if (!meta.tag_defs[key]) meta.tag_defs[key] = { name: key, similar: [] };
    });
    notify(`已定义标签 ${key}`);
}

async function removeTag(): Promise<void> {
    const usage = active.value;
    if (!usage) return;
    if (activeUsageCount.value > 0) {
        notify(`无法删除「${usage.key}」：仍被 ${summary(usage)} 引用`);
        return;
    }
    const ok = await askConfirm({
        title: "删除标签",
        message: `删除标签「${usage.key}」的定义？该标签没有被任何图片引用。`,
        confirmText: "删除",
        danger: true,
    });
    if (!ok) return;
    mutate((meta) => {
        delete meta.tag_defs[usage.key];
    });
    notify(`已删除标签 ${usage.key}`);
}

function openAdd(): void {
    addKey.value = "";
    addError.value = "";
    addOpen.value = true;
}

function confirmAdd(): void {
    const key = addKey.value.trim();
    if (!key) {
        addError.value = "标签 key 不能为空";
        return;
    }
    if (Object.prototype.hasOwnProperty.call(pack.meta.tag_defs, key)) {
        addError.value = "该标签已存在";
        return;
    }
    mutate((meta) => {
        meta.tag_defs[key] = { name: key, similar: [] };
    });
    addOpen.value = false;
    select(key);
    notify(`已添加标签 ${key}`);
}

function openRename(): void {
    if (!active.value?.defined) return;
    renameKey.value = active.value.key;
    renameError.value = "";
    renameOpen.value = true;
}

function confirmRename(): void {
    const key = active.value?.key ?? "";
    const name = renameKey.value.trim();
    if (!name || name === key) {
        renameOpen.value = false;
        return;
    }
    if (Object.prototype.hasOwnProperty.call(pack.meta.tag_defs, name)) {
        renameError.value = "已存在同名标签";
        return;
    }
    renameKeyOf(name);
    renameOpen.value = false;
    notify(`已把 ${key} 改名为 ${name}，引用同步更新`);
}

function goToImage(kind: "grid" | "click", file: string): void {
    if (kind === "grid") void router.push({ name: "grid", params: { id: props.id }, query: { file } });
    else void router.push({ name: "click", params: { id: props.id }, query: { file } });
}
</script>

<template>
    <div v-if="pack.id === props.id" class="space-y-6">
        <div class="flex flex-wrap items-baseline gap-3">
            <h1 class="text-2xl font-bold tracking-tight">标签</h1>
            <span class="text-xs text-on-background/40 tabular-nums">{{ index.usages.value.length }}</span>
            <AnriButton class="ml-auto" size="sm" @click="openAdd">
                <template #icon><PlusIcon class="h-4 w-4" /></template>
                添加标签
            </AnriButton>
        </div>

        <div class="grid gap-8 md:grid-cols-[260px_minmax(0,1fr)]">
            <aside
                class="space-y-3 md:sticky md:top-24 md:max-h-[calc(100vh-7rem)] md:self-start md:overflow-y-auto md:pr-1"
            >
                <AnriInput
                    :model-value="search"
                    placeholder="搜索标签"
                    search
                    allow-clear
                    size="sm"
                    @update:model-value="search = $event"
                />
                <div class="flex gap-1 text-xs">
                    <button
                        type="button"
                        class="rounded-lg px-2 py-1 transition-colors duration-200"
                        :class="
                            unusedOnly ? 'bg-primary/10 text-primary' : 'text-on-background/45 hover:bg-on-background/5'
                        "
                        @click="unusedOnly = !unusedOnly"
                    >
                        仅未使用
                    </button>
                    <button
                        type="button"
                        class="flex items-center gap-1 rounded-lg px-2 py-1 transition-colors duration-200"
                        :class="
                            sortByUsage
                                ? 'bg-primary/10 text-primary'
                                : 'text-on-background/45 hover:bg-on-background/5'
                        "
                        @click="sortByUsage = !sortByUsage"
                    >
                        <FunnelIcon class="h-3 w-3" />
                        按引用数
                    </button>
                </div>

                <ul class="space-y-0.5">
                    <li v-for="usage in visibleTags" :key="usage.key">
                        <button
                            type="button"
                            class="w-full rounded-lg px-2 py-1.5 text-left transition-colors duration-200"
                            :class="
                                usage.key === activeKey
                                    ? 'bg-primary/10 text-primary'
                                    : 'text-on-background/70 hover:bg-on-background/5'
                            "
                            @click="select(usage.key)"
                        >
                            <span class="flex items-center gap-1">
                                <span class="truncate text-sm">{{ usage.key }}</span>
                                <span
                                    v-if="!usage.defined"
                                    class="shrink-0 rounded bg-primary/10 px-1 text-[10px] text-primary"
                                >
                                    未定义
                                </span>
                                <span v-if="usage.unused" class="ml-auto shrink-0 text-[10px] text-on-background/35">
                                    未使用
                                </span>
                            </span>
                            <span class="mt-0.5 block truncate text-[11px] text-on-background/40">{{
                                summary(usage)
                            }}</span>
                        </button>
                    </li>
                    <li v-if="visibleTags.length === 0" class="py-8 text-center text-xs text-on-background/40">
                        没有匹配的标签
                    </li>
                </ul>
            </aside>

            <section v-if="active" class="min-w-0 space-y-8">
                <div class="space-y-4">
                    <div class="flex flex-wrap items-center gap-2">
                        <h2 class="text-lg font-semibold">{{ active.key }}</h2>
                        <span class="text-xs text-on-background/40">{{ activeDefined ? "已定义" : "未定义" }}</span>
                        <div class="ml-auto flex items-center gap-1">
                            <AnriButton v-if="activeDefined" variant="ghost" size="sm" @click="openRename">
                                修改 key
                            </AnriButton>
                            <AnriButton
                                v-if="activeDefined"
                                variant="ghost"
                                size="sm"
                                :disabled="activeUsageCount > 0"
                                @click="removeTag"
                            >
                                <template #icon><TrashIcon class="h-4 w-4" /></template>
                                删除
                            </AnriButton>
                        </div>
                    </div>

                    <AnriAlert v-if="!activeDefined" type="warn" title="尚未定义">
                        被图片引用但未定义。定义后可编辑显示名与相似标签。
                        <div class="mt-2">
                            <AnriButton size="sm" @click="defineDangling">定义此标签</AnriButton>
                        </div>
                    </AnriAlert>

                    <template v-else>
                        <div>
                            <label class="field-label" :for="`tag-name-${active.key}`">显示名</label>
                            <AnriInput
                                :id="`tag-name-${active.key}`"
                                :model-value="pack.meta.tag_defs[active.key]?.name ?? ''"
                                @update:model-value="setDisplayName"
                            />
                            <p v-for="issue in activeIssues" :key="issue.code" class="mt-1 text-xs text-primary">
                                {{ issue.message }}
                            </p>
                        </div>
                        <div>
                            <label class="field-label">相似标签</label>
                            <TagChipsInput
                                :model-value="pack.meta.tag_defs[active.key]?.similar ?? []"
                                :suggestions="similarSuggestions"
                                placeholder="添加相似标签"
                                :describe="describe"
                                @update:model-value="setSimilar"
                            />
                        </div>
                    </template>
                </div>

                <div class="space-y-3">
                    <div class="flex flex-wrap items-baseline gap-2">
                        <h3 class="text-sm font-medium text-on-background/50">引用此标签的图片</h3>
                        <span class="ml-auto text-xs text-on-background/40 tabular-nums">
                            {{ active.gridCount }} Grid · {{ active.clickCount }} Click
                        </span>
                    </div>

                    <div v-if="active.gridFiles.length" class="space-y-2">
                        <p class="text-[11px] text-on-background/40">Grid</p>
                        <div class="flex flex-wrap gap-2">
                            <button
                                v-for="file in active.gridFiles"
                                :key="file"
                                type="button"
                                class="h-16 w-16 overflow-hidden rounded-xl bg-surface/60 ring-primary/40 transition-shadow duration-200 hover:ring-2"
                                :title="file"
                                @click="goToImage('grid', file)"
                            >
                                <img
                                    :src="api.fileUrl(props.id, file, 128, fileVersion.get(file))"
                                    alt=""
                                    class="h-full w-full object-cover"
                                    loading="lazy"
                                />
                            </button>
                        </div>
                    </div>

                    <div v-if="active.clickFiles.length" class="space-y-2">
                        <p class="text-[11px] text-on-background/40">Click</p>
                        <div class="flex flex-wrap gap-2">
                            <button
                                v-for="file in active.clickFiles"
                                :key="file"
                                type="button"
                                class="h-16 w-16 overflow-hidden rounded-xl bg-surface/60 ring-primary/40 transition-shadow duration-200 hover:ring-2"
                                :title="file"
                                @click="goToImage('click', file)"
                            >
                                <img
                                    :src="api.fileUrl(props.id, file, 128, fileVersion.get(file))"
                                    alt=""
                                    class="h-full w-full object-cover"
                                    loading="lazy"
                                />
                            </button>
                        </div>
                    </div>

                    <p
                        v-if="!active.gridFiles.length && !active.clickFiles.length"
                        class="py-6 text-xs text-on-background/40"
                    >
                        此标签暂时没有被任何图片引用
                    </p>
                </div>
            </section>

            <section v-else class="empty-state">从左侧选择一个标签</section>
        </div>

        <AnriDialog v-model="addOpen" max-width="sm" @close="addOpen = false">
            <form class="space-y-4 p-6" @submit.prevent="confirmAdd">
                <h2 class="text-base font-semibold">添加标签</h2>
                <AnriInput v-model="addKey" placeholder="标签 key，例如：白毛" autofocus />
                <p v-if="addError" class="text-xs text-primary">{{ addError }}</p>
                <div class="flex justify-end gap-2">
                    <AnriButton variant="ghost" size="sm" @click="addOpen = false">取消</AnriButton>
                    <AnriButton type="submit" size="sm">添加</AnriButton>
                </div>
            </form>
        </AnriDialog>

        <AnriDialog v-model="renameOpen" max-width="sm" @close="renameOpen = false">
            <form class="space-y-4 p-6" @submit.prevent="confirmRename">
                <div>
                    <h2 class="text-base font-semibold">修改标签 key</h2>
                    <p class="mt-1 text-xs leading-relaxed text-on-background/60">
                        改名会同步更新 {{ renameImpact.files }} 张 Grid 图、{{ renameImpact.regions }} 个区域、{{
                            renameImpact.similar
                        }}
                        处相似引用。
                    </p>
                </div>
                <AnriInput v-model="renameKey" placeholder="新的标签 key" />
                <p v-if="renameError" class="text-xs text-primary">{{ renameError }}</p>
                <div class="flex justify-end gap-2">
                    <AnriButton variant="ghost" size="sm" @click="renameOpen = false">取消</AnriButton>
                    <AnriButton type="submit" size="sm">改名并同步</AnriButton>
                </div>
            </form>
        </AnriDialog>
    </div>

    <div v-else class="empty-state">正在打开素材包 {{ props.id }}…</div>
</template>
