<script setup lang="ts">
import { XMarkIcon } from "@heroicons/vue/24/outline";
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";

import { type SuggestionSource, useSuggestionGroups } from "../composables/useSuggestionGroups";
import SuggestionList from "./SuggestionList.vue";

const props = withDefaults(
    defineProps<{
        modelValue: string[];
        suggestions?: string[];
        /** 分组建议列表；提供时优先于扁平 suggestions，下拉按维度分组渲染。 */
        groupedSuggestions?: SuggestionSource["groupedSuggestions"];
        maxTags?: number;
        placeholder?: string;
        invalid?: boolean;
        /** 内部输入框的 aria-label；缺省时按 maxTags 推导 */
        inputLabel?: string;
        describe?: (key: string) => string;
    }>(),
    {
        suggestions: () => [],
        groupedSuggestions: undefined,
        maxTags: 0,
        placeholder: "添加标签…",
        invalid: false,
        inputLabel: undefined,
        describe: undefined,
    },
);

const emit = defineEmits<{ (event: "update:modelValue", value: string[]): void }>();

const root = ref<HTMLElement | null>(null);
const input = ref<HTMLInputElement | null>(null);
const text = ref("");
const open = ref(false);
const highlighted = ref(-1);
const composing = ref(false);

function accept(key: string): boolean {
    const query = text.value.trim().toLowerCase();
    return !props.modelValue.includes(key) && (!query || key.toLowerCase().includes(query));
}

const { dropdown, flat } = useSuggestionGroups(props, accept);

const hint = computed(() => (props.modelValue.length === 0 ? props.placeholder : ""));

watch(
    () => props.modelValue,
    () => {
        if (highlighted.value >= flat.value.length) highlighted.value = -1;
    },
);

function commit(value: string): void {
    const tag = value.trim();
    if (!tag) return;
    const next = props.maxTags === 1 ? [] : [...props.modelValue];
    if (!next.includes(tag)) next.push(tag);
    emit("update:modelValue", next);
    text.value = "";
    highlighted.value = -1;
    open.value = true;
}

function remove(tag: string): void {
    emit(
        "update:modelValue",
        props.modelValue.filter((item) => item !== tag),
    );
    input.value?.focus();
}

function pick(key: string): void {
    commit(key);
    input.value?.focus();
}

function onKeydown(event: KeyboardEvent): void {
    if (composing.value) return;
    switch (event.key) {
        case "Enter": {
            event.preventDefault();
            const selected = flat.value[highlighted.value];
            commit(selected ?? text.value);
            break;
        }
        case "ArrowDown":
            event.preventDefault();
            open.value = true;
            if (flat.value.length > 0) {
                highlighted.value = (highlighted.value + 1) % flat.value.length;
            }
            break;
        case "ArrowUp":
            event.preventDefault();
            if (flat.value.length > 0) {
                highlighted.value = highlighted.value <= 0 ? flat.value.length - 1 : highlighted.value - 1;
            }
            break;
        case "Escape":
            event.preventDefault();
            if (open.value) open.value = false;
            else text.value = "";
            break;
        case "Backspace":
            if (!text.value && props.modelValue.length > 0) {
                event.preventDefault();
                remove(props.modelValue[props.modelValue.length - 1]);
            }
            break;
        default:
            break;
    }
}

function onInput(): void {
    highlighted.value = -1;
    open.value = true;
}

function focusInput(): void {
    input.value?.focus();
}

function onDocumentMouseDown(event: MouseEvent): void {
    if (!root.value) return;
    if (!root.value.contains(event.target as Node)) open.value = false;
}

onMounted(() => document.addEventListener("mousedown", onDocumentMouseDown));
onBeforeUnmount(() => document.removeEventListener("mousedown", onDocumentMouseDown));
</script>

<template>
    <div ref="root" class="relative">
        <div
            class="flex h-full min-h-9 flex-wrap content-start items-center gap-1 rounded-xl bg-on-background/5 px-4 py-2 transition-colors duration-200 ease-out focus-within:bg-on-background/10"
            :class="invalid ? 'ring-2 ring-primary/40' : ''"
            @click="focusInput"
        >
            <span
                v-for="tag in modelValue"
                :key="tag"
                class="flex max-w-full items-center gap-1 rounded-lg bg-background/70 px-2 py-0.5 text-xs text-on-background/80"
            >
                <span class="truncate">{{ tag }}</span>
                <button
                    type="button"
                    class="shrink-0 rounded text-on-background/40 transition-colors duration-200 hover:text-primary"
                    :aria-label="`移除标签 ${tag}`"
                    @click.stop="remove(tag)"
                >
                    <XMarkIcon class="h-3 w-3" />
                </button>
            </span>
            <input
                ref="input"
                v-model="text"
                type="text"
                class="min-w-20 flex-1 bg-transparent px-1 py-0.5 text-xs text-on-background outline-none placeholder:text-on-background/30"
                :placeholder="hint"
                role="combobox"
                :aria-label="inputLabel ?? (maxTags === 1 ? '标签' : '添加标签')"
                :aria-expanded="open"
                aria-autocomplete="list"
                @focus="open = true"
                @input="onInput"
                @keydown="onKeydown"
                @compositionstart="composing = true"
                @compositionend="composing = false"
            />
        </div>

        <SuggestionList
            v-if="open && flat.length > 0"
            :groups="dropdown"
            :highlighted="highlighted"
            :describe="describe"
            @pick="pick"
        />
        <div
            v-else-if="open && text.trim()"
            class="absolute z-40 mt-1 w-full rounded-xl bg-surface/95 px-3 py-2 text-[11px] text-on-background/50 backdrop-blur"
        >
            无匹配标签，按 Enter 新建「{{ text.trim() }}」
        </div>
    </div>
</template>
