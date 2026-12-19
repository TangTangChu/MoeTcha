<script setup lang="ts">
defineProps<{ label: string; hint?: string }>();
</script>

<template>
    <div>
        <div class="field-label flex items-baseline gap-2">
            <span>{{ label }}</span>
            <span v-if="hint" class="ml-auto text-[11px] text-on-background/35">{{ hint }}</span>
        </div>
        <slot />
    </div>
</template>
