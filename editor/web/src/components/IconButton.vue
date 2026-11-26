<script setup lang="ts">
defineProps<{
    label: string;
    disabled?: boolean;
}>();

defineEmits<{ (event: "click"): void }>();
</script>

<template>
    <button
        type="button"
        :disabled="disabled"
        :aria-label="label"
        :title="label"
        class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl text-on-background/60 transition-colors duration-200 ease-out hover:bg-on-background/5 hover:text-on-background disabled:pointer-events-none disabled:opacity-40"
        @click="$emit('click')"
    >
        <slot />
    </button>
</template>
