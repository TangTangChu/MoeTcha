<script setup lang="ts">
import { AnriAlert, AnriButton, AnriDialog, AnriSpinner } from "anri-ui";
import { ref, watch } from "vue";

import type { InspectResult } from "../api/types";
import { inspectNow, pack } from "../stores/pack";
import { notify } from "../stores/ui";

const model = defineModel<boolean>({ default: false });
const result = ref<InspectResult | null>(null);
const running = ref(false);

async function run(): Promise<void> {
    running.value = true;
    try {
        result.value = await inspectNow();
        notify(result.value?.loadable ? "检查通过：线上服务可以加载这个包" : "检查未通过");
    } finally {
        running.value = false;
    }
}

watch(model, (open) => {
    if (open && pack.id && !running.value) void run();
});
</script>

<template>
    <AnriDialog v-model="model" max-width="lg" @close="model = false">
        <div class="space-y-4 p-6">
            <div>
                <h2 class="text-base font-semibold">素材包检查</h2>
                <p class="mt-1 text-xs leading-relaxed text-on-background/60">
                    用线上加载器加载一次，确认能否加载、能否生成题目。
                </p>
            </div>

            <div class="flex items-center gap-2">
                <AnriButton size="sm" :loading="running" @click="run">开始检查</AnriButton>
                <span v-if="result" class="text-xs" :class="result.loadable ? 'text-primary' : 'text-on-background/50'">
                    {{ result.loadable ? "线上可加载" : "线上无法加载" }}
                </span>
            </div>

            <div v-if="!result && !running" class="empty-state py-6">尚未检查</div>
            <div v-if="running" class="flex justify-center py-6">
                <AnriSpinner />
            </div>

            <template v-if="result">
                <AnriAlert v-if="result.error" type="error" title="未通过">
                    {{ result.error }}
                </AnriAlert>
                <AnriAlert v-else type="succ" title="通过"> 加载与索引构建通过。 </AnriAlert>

                <dl v-if="result.counts" class="grid grid-cols-2 gap-2 sm:grid-cols-3">
                    <div class="rounded-xl bg-on-background/5 px-3 py-2">
                        <dt class="text-[11px] text-on-background/50">素材包</dt>
                        <dd class="tabular-nums text-sm">{{ result.counts.packs }}</dd>
                    </div>
                    <div class="rounded-xl bg-on-background/5 px-3 py-2">
                        <dt class="text-[11px] text-on-background/50">Grid 图</dt>
                        <dd class="tabular-nums text-sm">{{ result.counts.grid_images }}</dd>
                    </div>
                    <div class="rounded-xl bg-on-background/5 px-3 py-2">
                        <dt class="text-[11px] text-on-background/50">Grid 标签</dt>
                        <dd class="tabular-nums text-sm">{{ result.counts.grid_tags }}</dd>
                    </div>
                    <div class="rounded-xl bg-on-background/5 px-3 py-2">
                        <dt class="text-[11px] text-on-background/50">Click 图</dt>
                        <dd class="tabular-nums text-sm">{{ result.counts.click_images }}</dd>
                    </div>
                    <div class="rounded-xl bg-on-background/5 px-3 py-2">
                        <dt class="text-[11px] text-on-background/50">Click 标签</dt>
                        <dd class="tabular-nums text-sm">{{ result.counts.click_tags }}</dd>
                    </div>
                </dl>

                <ul v-if="result.issues.length" class="space-y-1">
                    <li
                        v-for="(issue, i) in result.issues"
                        :key="`${issue.code}-${i}`"
                        class="rounded-lg bg-on-background/5 px-3 py-2 text-xs text-on-background/70"
                    >
                        {{ issue.message }}
                    </li>
                </ul>
            </template>
        </div>
    </AnriDialog>
</template>
