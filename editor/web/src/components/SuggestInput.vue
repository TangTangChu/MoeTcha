<script setup lang="ts">
import { AnriInput } from "anri-ui";
import { onBeforeUnmount, onMounted, ref, watch } from "vue";

import { type SuggestionSource, useSuggestionGroups } from "../composables/useSuggestionGroups";
import SuggestionList from "./SuggestionList.vue";

const props = withDefaults(
    defineProps<{
        suggestions?: string[];
        groupedSuggestions?: SuggestionSource["groupedSuggestions"];
        describe?: (key: string) => string;
        inputLabel: string;
        placeholder?: string;
    }>(),
    {
        suggestions: () => [],
        groupedSuggestions: undefined,
        describe: undefined,
        placeholder: "",
    },
);

const model = defineModel<string>({ required: true });

// 输入过程中只改草稿，回车、选中候选或失焦才写回：撤销记录按次计，
// 依赖该值的分组列表也不会跟着每个字符重排。
const draft = ref(model.value);
watch(model, (value) => {
    draft.value = value;
});

const root = ref<HTMLElement | null>(null);
const open = ref(false);
const highlighted = ref(-1);

function accept(key: string): boolean {
    const query = draft.value.trim().toLowerCase();
    return key.toLowerCase() !== query && (!query || key.toLowerCase().includes(query));
}

const { dropdown, flat } = useSuggestionGroups(props, accept);

function commit(raw: string): void {
    const value = raw.trim();
    draft.value = value;
    if (value !== model.value) model.value = value;
}

function pick(key: string): void {
    highlighted.value = -1;
    open.value = false;
    commit(key);
}

function onDraft(value: string | number): void {
    highlighted.value = -1;
    open.value = true;
    draft.value = String(value);
    if (value === "") commit("");
}

function onBlur(): void {
    open.value = false;
    commit(draft.value);
}

function onKeydown(event: KeyboardEvent): void {
    if (event.isComposing) return;
    switch (event.key) {
        case "ArrowDown":
            event.preventDefault();
            open.value = true;
            if (flat.value.length > 0) highlighted.value = (highlighted.value + 1) % flat.value.length;
            break;
        case "ArrowUp":
            event.preventDefault();
            if (flat.value.length > 0) {
                highlighted.value = highlighted.value <= 0 ? flat.value.length - 1 : highlighted.value - 1;
            }
            break;
        case "Enter": {
            event.preventDefault();
            const selected = flat.value[highlighted.value];
            if (selected === undefined) commit(draft.value);
            else pick(selected);
            break;
        }
        case "Escape":
            open.value = false;
            break;
        default:
            break;
    }
}

function onDocumentMouseDown(event: MouseEvent): void {
    if (root.value && !root.value.contains(event.target as Node)) open.value = false;
}

onMounted(() => document.addEventListener("mousedown", onDocumentMouseDown));
onBeforeUnmount(() => document.removeEventListener("mousedown", onDocumentMouseDown));
</script>

<template>
    <div ref="root" class="relative">
        <AnriInput
            :model-value="draft"
            size="sm"
            allow-clear
            :placeholder="placeholder"
            :clear-label="`清除${inputLabel}`"
            role="combobox"
            :aria-label="inputLabel"
            :aria-expanded="open"
            aria-autocomplete="list"
            @update:model-value="onDraft"
            @keydown="onKeydown"
            @focus="open = true"
            @blur="onBlur"
        />

        <SuggestionList
            v-if="open && flat.length > 0"
            :groups="dropdown"
            :highlighted="highlighted"
            :describe="describe"
            @pick="pick"
        />
    </div>
</template>
