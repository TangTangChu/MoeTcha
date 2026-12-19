<script setup lang="ts">
import { AnriButton, AnriDialog, AnriSelect, AnriThemeToggle, AnriInput } from "anri-ui";
import {
    ArrowPathIcon,
    ArrowUturnLeftIcon,
    ArrowUturnRightIcon,
    CheckCircleIcon,
    ChevronDownIcon,
    EyeIcon,
    ExclamationTriangleIcon,
} from "@heroicons/vue/24/outline";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { RouterLink, RouterView, useRoute, useRouter } from "vue-router";

import { ApiError, api, setToken } from "../api/client";
import BackgroundFx from "./BackgroundFx.vue";
import IconButton from "./IconButton.vue";
import InspectDialog from "./InspectDialog.vue";
import PreviewDrawer from "./PreviewDrawer.vue";
import ValidationPanel from "./ValidationPanel.vue";
import { useHotkeys } from "../composables/useHotkeys";
import { catalog, refreshOverview, refreshPacks } from "../stores/catalog";
import { canRedo, canUndo, openPack, pack, redo, savePack, undo } from "../stores/pack";
import {
    type DiscardChoice,
    closeTokenGate,
    notify,
    requireToken,
    resolveConfirm,
    resolveDiscard,
    toggleTheme,
    ui,
} from "../stores/ui";

const router = useRouter();
const current = useRoute();
const booting = ref(true);

const navItems = [
    { name: "settings", label: "设置" },
    { name: "tags", label: "标签" },
    { name: "grid", label: "Grid 图片" },
    { name: "click", label: "Click 图片" },
    { name: "compose", label: "合成" },
] as const;

const packOptions = computed(() =>
    catalog.packs.map((item) => ({
        label: item.broken ? `${item.id}（${item.broken}）` : item.pack_name || item.id,
        value: item.id,
    })),
);

const issueCount = computed(() => pack.issues.length);
const hasPack = computed(() => pack.id !== "");
// 画布类页面与合成页需要更宽的内容区。
const mainWidthClass = computed(() =>
    current.name === "click" || current.name === "compose" ? "max-w-[1440px]" : "max-w-5xl",
);

async function boot(): Promise<void> {
    booting.value = true;
    await refreshOverview();
    if (ui.tokenRequired && !hasStoredToken()) {
        requireToken();
        booting.value = false;
        return;
    }
    await refreshPacks();
    booting.value = false;
    const id = current.params.id;
    if (typeof id === "string" && id && pack.id !== id) await openPack(id);
}

function hasStoredToken(): boolean {
    try {
        return Boolean(window.sessionStorage.getItem("moetcha-editor-token"));
    } catch {
        return false;
    }
}

async function submitToken(): Promise<void> {
    const value = ui.tokenInput.trim();
    if (!value) {
        ui.tokenError = "请输入编辑器令牌";
        return;
    }
    setToken(value);
    try {
        await api.overview();
        closeTokenGate();
        ui.tokenRequired = false;
        await refreshPacks();
        notify("令牌已通过验证");
    } catch (err) {
        if (err instanceof ApiError && err.code === "UNAUTHORIZED") {
            setToken("");
            ui.tokenError = "令牌无效，请重新输入";
            return;
        }
        ui.tokenError = (err as Error).message;
    }
}

function onUnauthorized(): void {
    setToken("");
    requireToken();
}

async function switchPack(value: string | number): Promise<void> {
    const id = String(value);
    if (!id || id === pack.id) return;
    await router.push({ name: "settings", params: { id } });
}

async function saveAll(): Promise<void> {
    if (!hasPack.value) return;
    await savePack();
}

async function reloadFromDisk(): Promise<void> {
    if (!hasPack.value) return;
    const ok = await openPack(pack.id);
    if (ok) notify("已从磁盘重新加载");
}

watch(
    () => current.params.id,
    async (id) => {
        if (typeof id === "string" && id && id !== pack.id) await openPack(id);
    },
);

const onBeforeUnload = (event: BeforeUnloadEvent): void => {
    if (!pack.dirty) return;
    event.preventDefault();
    event.returnValue = "";
};

onMounted(() => {
    void boot();
    window.addEventListener("beforeunload", onBeforeUnload);
    window.addEventListener("editor:unauthorized", onUnauthorized);
});

onBeforeUnmount(() => {
    window.removeEventListener("beforeunload", onBeforeUnload);
    window.removeEventListener("editor:unauthorized", onUnauthorized);
});

useHotkeys([
    { keys: "mod+s", handler: () => void saveAll(), allowInInput: true },
    { keys: "mod+z", handler: () => undo(), allowInInput: true },
    { keys: "mod+shift+z", handler: () => redo(), allowInInput: true },
    { keys: "mod+y", handler: () => redo(), allowInInput: true },
    { keys: "mod+p", handler: () => (ui.previewOpen = !ui.previewOpen), allowInInput: true },
    {
        keys: "escape",
        handler: () => {
            if (ui.validationOpen) ui.validationOpen = false;
        },
    },
]);

function onDiscard(choice: DiscardChoice): void {
    resolveDiscard(choice);
}

function tokenGateValue(value: string | number): void {
    ui.tokenInput = String(value);
    ui.tokenError = "";
}
</script>

<template>
    <div class="relative min-h-screen overflow-x-clip selection:bg-primary/30">
        <BackgroundFx />

        <header class="sticky top-0 z-30 px-4 pt-3 sm:px-6">
            <div class="mx-auto w-full max-w-5xl rounded-2xl bg-surface/60 backdrop-blur">
                <div class="flex flex-wrap items-center gap-2 px-3 py-2 sm:px-4">
                    <RouterLink
                        to="/"
                        class="rounded-lg px-2 py-1 text-sm font-bold text-primary transition-colors duration-200 hover:bg-primary/5"
                    >
                        MoeTcha
                    </RouterLink>

                    <AnriSelect
                        v-if="hasPack"
                        :model-value="pack.id"
                        :options="packOptions"
                        align="left"
                        width-class="w-60"
                        @update:model-value="switchPack"
                    >
                        <template #trigger="{ toggle }">
                            <button
                                type="button"
                                class="flex max-w-56 items-center gap-1 rounded-lg px-2 py-1 text-sm text-on-background/70 transition-colors duration-200 hover:bg-on-background/5"
                                @click="toggle"
                            >
                                <span class="truncate">{{ pack.meta.pack_name || pack.id }}</span>
                                <span
                                    v-if="pack.dirty"
                                    class="h-1.5 w-1.5 shrink-0 rounded-full bg-primary"
                                    aria-label="有未保存修改"
                                />
                                <ChevronDownIcon class="h-3.5 w-3.5 shrink-0 text-on-background/40" />
                            </button>
                        </template>
                    </AnriSelect>

                    <div class="ml-auto flex items-center gap-0.5">
                        <template v-if="hasPack">
                            <IconButton label="撤销" :disabled="!canUndo" @click="undo()">
                                <ArrowUturnLeftIcon class="h-4 w-4" />
                            </IconButton>
                            <IconButton label="重做" :disabled="!canRedo" @click="redo()">
                                <ArrowUturnRightIcon class="h-4 w-4" />
                            </IconButton>
                            <IconButton label="从磁盘重新加载" @click="reloadFromDisk">
                                <ArrowPathIcon class="h-4 w-4" />
                            </IconButton>
                            <IconButton label="检查素材包" @click="ui.inspectOpen = true">
                                <CheckCircleIcon class="h-4 w-4" />
                            </IconButton>
                            <IconButton
                                :label="ui.previewOpen ? '关闭题目预览' : '题目预览'"
                                @click="ui.previewOpen = !ui.previewOpen"
                            >
                                <EyeIcon class="h-4 w-4" />
                            </IconButton>
                            <button
                                v-if="issueCount > 0"
                                type="button"
                                class="flex min-h-9 items-center gap-1 rounded-lg px-2 text-xs text-primary transition-colors duration-200 hover:bg-primary/10"
                                @click="ui.validationOpen = !ui.validationOpen"
                            >
                                <ExclamationTriangleIcon class="h-3.5 w-3.5" />
                                {{ issueCount }}
                            </button>
                        </template>
                        <AnriThemeToggle :is-dark="ui.theme === 'dark'" @toggle="toggleTheme" />
                        <AnriButton
                            v-if="hasPack"
                            size="sm"
                            :variant="pack.dirty ? 'primary' : 'ghost'"
                            :loading="pack.saving"
                            @click="saveAll"
                        >
                            保存
                        </AnriButton>
                    </div>
                </div>

                <div v-if="hasPack" class="flex items-center gap-1 px-3 pb-2 sm:px-4">
                    <nav class="flex min-w-0 items-center gap-1 overflow-x-auto" aria-label="编辑器视图">
                        <RouterLink
                            v-for="item in navItems"
                            :key="item.name"
                            :to="{ name: item.name, params: { id: pack.id } }"
                            class="shrink-0 rounded-lg px-2.5 py-1 text-sm text-on-background/50 transition-colors duration-200 hover:bg-on-background/5 hover:text-on-background"
                            active-class="bg-primary/10 text-primary"
                        >
                            {{ item.label }}
                        </RouterLink>
                    </nav>
                    <p
                        class="ml-auto hidden min-w-0 max-w-[45%] truncate text-[11px] text-on-background/40 md:block"
                        :title="ui.status"
                    >
                        {{ ui.status }}
                    </p>
                </div>
            </div>
        </header>

        <main class="relative z-10 mx-auto w-full px-4 py-6 sm:px-6 sm:py-8" :class="mainWidthClass">
            <div v-if="booting" class="empty-state">正在加载编辑器…</div>
            <RouterView v-else />
        </main>

        <ValidationPanel />
        <PreviewDrawer v-model="ui.previewOpen" />
        <InspectDialog v-model="ui.inspectOpen" />

        <AnriDialog
            :model-value="ui.tokenGate"
            :show-close-button="false"
            :close-on-backdrop="false"
            max-width="sm"
            @close="closeTokenGate"
        >
            <form class="space-y-4 p-6" @submit.prevent="submitToken">
                <div>
                    <h2 class="text-base font-semibold">需要编辑器令牌</h2>
                    <p class="mt-1 text-xs leading-relaxed text-on-background/60">
                        本机编辑器要求 EDITOR_TOKEN，令牌只保存在当前标签页。
                    </p>
                </div>
                <AnriInput
                    :model-value="ui.tokenInput"
                    type="password"
                    placeholder="EDITOR_TOKEN"
                    @update:model-value="tokenGateValue"
                />
                <p v-if="ui.tokenError" class="text-xs text-primary">{{ ui.tokenError }}</p>
                <div class="flex justify-end">
                    <AnriButton type="submit" size="sm">验证并进入</AnriButton>
                </div>
            </form>
        </AnriDialog>

        <AnriDialog
            :model-value="ui.discard !== null"
            :show-close-button="false"
            :close-on-backdrop="false"
            max-width="sm"
            @close="onDiscard('cancel')"
        >
            <div v-if="ui.discard" class="space-y-4 p-6">
                <div>
                    <h2 class="text-base font-semibold">{{ ui.discard.title }}</h2>
                    <p class="mt-1 text-xs leading-relaxed text-on-background/60">{{ ui.discard.message }}</p>
                </div>
                <div class="flex flex-wrap justify-end gap-2">
                    <AnriButton variant="ghost" size="sm" @click="onDiscard('cancel')">取消</AnriButton>
                    <AnriButton variant="ghost" size="sm" @click="onDiscard('discard')">放弃修改</AnriButton>
                    <AnriButton variant="primary" size="sm" @click="onDiscard('save')">保存</AnriButton>
                </div>
            </div>
        </AnriDialog>

        <AnriDialog
            :model-value="ui.confirm !== null"
            :show-close-button="false"
            :close-on-backdrop="false"
            max-width="sm"
            @close="resolveConfirm(false)"
        >
            <div v-if="ui.confirm" class="space-y-4 p-6">
                <div>
                    <h2 class="text-base font-semibold">{{ ui.confirm.title }}</h2>
                    <p class="mt-1 text-xs leading-relaxed whitespace-pre-line text-on-background/60">
                        {{ ui.confirm.message }}
                    </p>
                </div>
                <div class="flex flex-wrap justify-end gap-2">
                    <AnriButton variant="ghost" size="sm" @click="resolveConfirm(false)">
                        {{ ui.confirm.cancelText }}
                    </AnriButton>
                    <AnriButton
                        :variant="ui.confirm.danger ? 'primary' : 'soft'"
                        size="sm"
                        @click="resolveConfirm(true)"
                    >
                        {{ ui.confirm.confirmText }}
                    </AnriButton>
                </div>
            </div>
        </AnriDialog>
    </div>
</template>
