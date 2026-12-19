<script setup lang="ts">
import { AnriAlert, AnriButton, AnriSpinner, AnriInput } from "anri-ui";
import { ArrowRightIcon, FolderPlusIcon, PlusIcon, TrashIcon } from "@heroicons/vue/24/outline";
import { computed, onMounted, ref } from "vue";
import { useRouter } from "vue-router";

import { api } from "../api/client";
import type { PackSummary } from "../api/types";
import IconButton from "../components/IconButton.vue";
import { catalog, createPack, deletePack, refreshPacks } from "../stores/catalog";
import { closePack, openPack, pack } from "../stores/pack";
import { askConfirm, notify, ui } from "../stores/ui";

const router = useRouter();
const newId = ref("");
const importing = ref(false);
const folderInput = ref<HTMLInputElement | null>(null);

const packs = computed(() => catalog.packs);

onMounted(() => {
    void refreshPacks();
    // 挂载后设置 webkitdirectory（不在标准属性类型里）。
    if (folderInput.value) folderInput.value.webkitdirectory = true;
});

async function create(): Promise<void> {
    const id = newId.value.trim();
    if (!id) {
        notify("请输入素材包 ID");
        return;
    }
    const created = await createPack(id);
    if (!created) return;
    newId.value = "";
    await openPack(created);
    await router.push({ name: "settings", params: { id: created } });
}

async function removeItem(item: PackSummary): Promise<void> {
    const ok = await askConfirm({
        title: "删除素材包",
        message: `将删除素材包「${item.pack_name || item.id}」及其全部图片，无法撤销。`,
        confirmText: "删除",
        danger: true,
    });
    if (!ok) return;
    const deleted = await deletePack(item.id);
    if (deleted && pack.id === item.id) {
        closePack();
        await router.push({ name: "packs" });
    }
}

async function openItem(item: PackSummary): Promise<void> {
    const ok = await openPack(item.id);
    if (ok) await router.push({ name: "settings", params: { id: item.id } });
}

function formatTime(value: string): string {
    if (!value) return "";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    return date.toLocaleString("zh-CN", { hour12: false });
}

function pickFolder(): void {
    folderInput.value?.click();
}

async function onFolderPicked(event: Event): Promise<void> {
    const input = event.target as HTMLInputElement;
    const files = Array.from(input.files ?? []).filter((file) => /\.(webp|png|jpe?g|gif|bmp)$/i.test(file.name));
    input.value = "";
    if (files.length === 0) {
        notify("所选文件夹里没有受支持的图片");
        return;
    }
    const first = files[0] as File & { webkitRelativePath?: string };
    const relative = first.webkitRelativePath ?? "";
    const folderName = relative.includes("/") ? relative.split("/")[0] : "imported_pack";
    const id =
        folderName
            .replace(/[<>:"/\\|?*\s]+/g, "_")
            .replace(/^\.+/, "")
            .slice(0, 64) || "imported_pack";

    importing.value = true;
    ui.busy = true;
    try {
        const existing = catalog.packs.find((item) => item.id === id);
        if (!existing) {
            const created = await createPack(id);
            if (!created) return;
        }
        let done = 0;
        for (const file of files) {
            done += 1;
            notify(`正在导入 ${done}/${files.length}：${file.name}`);
            try {
                await api.uploadImage(id, file);
            } catch (err) {
                notify(`导入 ${file.name} 失败：${(err as Error).message}`);
                return;
            }
        }
        await refreshPacks();
        await openPack(id);
        await router.push({ name: "grid", params: { id } });
        notify(`已导入 ${files.length} 张，请裁剪并打标签`);
    } finally {
        importing.value = false;
        ui.busy = false;
    }
}
</script>

<template>
    <div class="space-y-8">
        <header>
            <h1 class="text-2xl font-bold tracking-tight">素材包</h1>
            <p v-if="catalog.overview" class="code-text mt-1">{{ catalog.overview.packs_dir }}</p>
        </header>

        <form class="flex flex-wrap items-center gap-2" @submit.prevent="create">
            <div class="w-full sm:w-72">
                <AnriInput
                    :model-value="newId"
                    placeholder="新建素材包，例如 GalGame 角色包"
                    @update:model-value="newId = String($event)"
                />
            </div>
            <AnriButton type="submit" size="sm" :loading="catalog.creating">
                <template #icon><PlusIcon class="h-4 w-4" /></template>
                新建
            </AnriButton>
            <AnriButton variant="ghost" size="sm" :loading="importing" @click="pickFolder">
                <template #icon><FolderPlusIcon class="h-4 w-4" /></template>
                从文件夹导入
            </AnriButton>
            <input ref="folderInput" type="file" class="hidden" multiple @change="onFolderPicked" />
        </form>

        <AnriAlert v-if="catalog.error" type="error" title="读取失败">{{ catalog.error }}</AnriAlert>

        <div v-if="catalog.loading && packs.length === 0" class="flex justify-center py-12">
            <AnriSpinner />
        </div>

        <div v-else-if="packs.length === 0" class="empty-state">还没有素材包。</div>

        <ul v-else class="space-y-1">
            <li
                v-for="item in packs"
                :key="item.id"
                class="flex flex-wrap items-center gap-3 rounded-xl px-3 py-3 transition-colors duration-200 hover:bg-on-background/5"
            >
                <button type="button" class="min-w-0 flex-1 text-left" @click="openItem(item)">
                    <p class="flex items-center gap-2 truncate text-sm font-medium">
                        {{ item.pack_name || item.id }}
                        <span v-if="item.id !== item.pack_name" class="code-text">{{ item.id }}</span>
                    </p>
                    <p class="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-on-background/45">
                        <span class="tabular-nums">Grid {{ item.grid_images }}</span>
                        <span class="tabular-nums">Click {{ item.click_images }}</span>
                        <span class="tabular-nums">标签 {{ item.tags }}</span>
                        <span v-if="item.dangling_tags" class="tabular-nums text-primary"
                            >未定义 {{ item.dangling_tags }}</span
                        >
                        <span v-if="item.broken" class="text-primary">{{ item.broken }}</span>
                        <span v-else-if="item.issues" class="tabular-nums text-primary"
                            >{{ item.issues }} 个结构问题</span
                        >
                        <span v-if="item.updated_at">{{ formatTime(item.updated_at) }}</span>
                    </p>
                </button>
                <div class="flex items-center gap-1">
                    <AnriButton variant="ghost" size="sm" @click="openItem(item)">
                        <template #icon><ArrowRightIcon class="h-4 w-4" /></template>
                        打开
                    </AnriButton>
                    <IconButton label="删除素材包" @click="removeItem(item)">
                        <TrashIcon class="h-4 w-4" />
                    </IconButton>
                </div>
            </li>
        </ul>
    </div>
</template>
