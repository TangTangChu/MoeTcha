<script setup lang="ts">
import { AnriAlert, AnriButton } from "anri-ui";
import { ArrowTopRightOnSquareIcon, XMarkIcon } from "@heroicons/vue/24/outline";
import { computed } from "vue";
import { useRouter } from "vue-router";

import type { Issue } from "../api/types";
import { pack, validateNow } from "../stores/pack";
import { notify, ui } from "../stores/ui";
import IconButton from "./IconButton.vue";

const router = useRouter();
const issues = computed(() => pack.issues);

async function jump(issue: Issue): Promise<void> {
    const target = issue.target;
    const file = target?.file ?? "";
    if (target?.kind === "grid" && file) {
        await router.push({ name: "grid", params: { id: pack.id }, query: { file } });
    } else if (target?.kind === "click" && file) {
        await router.push({ name: "click", params: { id: pack.id }, query: { file } });
    } else if (target?.kind === "tag" && target.tag) {
        await router.push({ name: "tags", params: { id: pack.id }, query: { tag: target.tag } });
    } else {
        await router.push({ name: "settings", params: { id: pack.id } });
    }
    ui.validationOpen = false;
}

async function revalidate(): Promise<void> {
    const result = await validateNow();
    notify(result.length === 0 ? "校验通过" : `仍有 ${result.length} 个问题`);
}
</script>

<template>
    <Transition
        enter-active-class="transition-all duration-200 ease-out"
        enter-from-class="opacity-0 translate-y-2"
        leave-active-class="transition-all duration-150 ease-in"
        leave-to-class="opacity-0 translate-y-2"
    >
        <aside
            v-if="ui.validationOpen && pack.id"
            class="fixed inset-x-3 bottom-12 z-40 mx-auto max-h-[45vh] max-w-3xl overflow-hidden rounded-2xl bg-surface/95 backdrop-blur"
            role="dialog"
            aria-label="校验问题"
        >
            <div class="flex items-center gap-2 px-4 pt-3">
                <h2 class="text-sm font-semibold">校验问题</h2>
                <span class="text-xs text-on-background/50">{{ issues.length }} 项</span>
                <div class="ml-auto flex items-center gap-1">
                    <AnriButton variant="ghost" size="sm" @click="revalidate">重新校验</AnriButton>
                    <IconButton label="关闭" @click="ui.validationOpen = false">
                        <XMarkIcon class="h-4 w-4" />
                    </IconButton>
                </div>
            </div>

            <div class="max-h-[34vh] overflow-y-auto px-4 pb-4 pt-2">
                <AnriAlert v-if="issues.length === 0" type="succ" title="通过">
                    当前素材包没有发现结构问题。
                </AnriAlert>
                <ul v-else class="space-y-2">
                    <li
                        v-for="(issue, i) in issues"
                        :key="`${issue.code}-${i}`"
                        class="flex items-start gap-2 rounded-xl bg-on-background/5 px-3 py-2"
                    >
                        <div class="min-w-0 flex-1">
                            <p class="text-xs text-on-background/80">{{ issue.message }}</p>
                            <p class="code-text mt-0.5">{{ issue.scope }} · {{ issue.code }}</p>
                        </div>
                        <button
                            type="button"
                            class="flex shrink-0 items-center gap-1 rounded-lg px-2 py-1 text-xs text-primary transition-colors duration-200 hover:bg-primary/5"
                            @click="jump(issue)"
                        >
                            <ArrowTopRightOnSquareIcon class="h-3.5 w-3.5" />
                            定位
                        </button>
                    </li>
                </ul>
            </div>
        </aside>
    </Transition>
</template>
