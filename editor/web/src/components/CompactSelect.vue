<script setup lang="ts">
import { AnriSelect } from "anri-ui";
import { computed } from "vue";

import type { TargetOption } from "../composables/challengeTarget";

const props = withDefaults(
    defineProps<{
        options: TargetOption[];
        label?: string;
        placeholder?: string;
        align?: "left" | "right";
        widthClass?: string;
    }>(),
    { label: "", placeholder: "请选择", align: "left", widthClass: "w-56" },
);

const model = defineModel<string>({ required: true });

const current = computed(
    () => props.options.find((option) => option.value === model.value)?.label ?? props.placeholder,
);
</script>

<template>
    <AnriSelect
        :model-value="model"
        :options="options"
        :align="align"
        :width-class="widthClass"
        panel-class="max-h-64 overflow-y-auto overscroll-contain"
        @update:model-value="model = String($event)"
    >
        <template #trigger="{ toggle }">
            <button type="button" class="compact-select" @click="toggle">
                <span v-if="label" class="shrink-0 text-on-background/45">{{ label }}：</span>
                <span class="truncate">{{ current }}</span>
            </button>
        </template>
    </AnriSelect>
</template>
