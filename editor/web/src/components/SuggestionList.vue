<script setup lang="ts">
import type { SuggestionGroup } from "../composables/useSuggestionGroups";

defineProps<{
    groups: SuggestionGroup[];
    highlighted: number;
    describe?: (key: string) => string;
}>();

const emit = defineEmits<{ (event: "pick", key: string): void }>();
</script>

<template>
    <div
        role="listbox"
        class="absolute z-40 mt-1 max-h-56 w-full overflow-y-auto rounded-xl bg-surface/95 p-1 backdrop-blur"
    >
        <template v-for="group in groups" :key="group.name || '__ungrouped'">
            <div
                v-if="group.name"
                class="flex items-center gap-2 px-2 pb-0.5 pt-1.5 text-[10px] text-on-background/40"
            >
                <span class="truncate">{{ group.name }}</span>
            </div>
            <button
                v-for="item in group.keys"
                :key="item.key"
                type="button"
                class="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left transition-colors duration-200"
                :class="item.index === highlighted ? 'bg-primary/10 text-primary' : 'hover:bg-on-background/5'"
                role="option"
                :aria-selected="item.index === highlighted"
                @mousedown.prevent="emit('pick', item.key)"
            >
                <span class="truncate text-xs">{{ item.key }}</span>
                <span v-if="describe" class="ml-auto shrink-0 text-[10px] text-on-background/40">
                    {{ describe(item.key) }}
                </span>
            </button>
        </template>
    </div>
</template>
