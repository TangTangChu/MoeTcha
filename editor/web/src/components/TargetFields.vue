<script setup lang="ts">
import { AnriSelector, AnriSwitch } from "anri-ui";
import { computed, watch } from "vue";

import {
    type ChallengeTarget,
    type TargetKind,
    type TargetMode,
    targetOptions,
    type TargetOption,
} from "../composables/challengeTarget";
import { pack } from "../stores/pack";
import CompactSelect from "./CompactSelect.vue";
import TagChipsInput from "./TagChipsInput.vue";

const props = defineProps<{ kind: TargetKind }>();

const model = defineModel<ChallengeTarget>({ required: true });

const modeOptions = [
    { label: "单目标", value: "tag" },
    { label: "多目标", value: "tags" },
    { label: "维度", value: "dimension" },
];

const matchOptions = [
    { label: "任一", value: "any" },
    { label: "全部", value: "all" },
];

const targetList = computed<TargetOption[]>(() => [
    { value: "", label: "随机" },
    ...targetOptions(pack.meta, props.kind),
]);

const suggestions = computed(() => targetList.value.filter((option) => option.value).map((option) => option.value));

const dimensions = computed(() =>
    Object.keys(pack.meta.tag_groups ?? {}).map((name) => ({ value: name, label: name })),
);

function describe(key: string): string {
    return targetList.value.find((option) => option.value === key)?.hint ?? "";
}

function patch(partial: Partial<ChallengeTarget>): void {
    model.value = { ...model.value, ...partial };
}

// 题型变化后目标集合随之变化：Click 侧没有作品与角色，也不支持 all 匹配，
// 已失效的目标被清掉而不是留给服务端报错。
watch(
    () => props.kind,
    (kind) => {
        const target = model.value;
        const valid = new Set(targetOptions(pack.meta, kind).map((option) => option.value));
        if (target.mode === "tag" && target.tag && !valid.has(target.tag)) {
            patch({ tag: "" });
            return;
        }
        if (target.mode !== "tags") return;
        const tags = target.tags.filter((tag) => valid.has(tag));
        if (tags.length === target.tags.length && (kind !== "click" || target.match === "any")) return;
        patch({
            tags,
            match: kind === "click" ? "any" : target.match,
            mode: tags.length === 0 ? "tag" : target.mode,
        });
    },
);
</script>

<template>
    <div class="space-y-2">
        <div class="flex items-center gap-2">
            <AnriSelector
                :model-value="model.mode"
                :options="modeOptions"
                variant="text"
                @update:model-value="patch({ mode: $event as TargetMode })"
            />
            <label
                v-if="model.mode !== 'dimension'"
                class="ml-auto flex cursor-pointer items-center gap-1.5 text-xs text-on-background/60"
            >
                否定
                <AnriSwitch
                    :model-value="model.negate"
                    size="sm"
                    @update:model-value="patch({ negate: Boolean($event) })"
                />
            </label>
        </div>

        <CompactSelect
            v-if="model.mode === 'tag'"
            :model-value="model.tag"
            :options="targetList"
            label="目标"
            @update:model-value="patch({ tag: $event })"
        />
        <template v-else-if="model.mode === 'tags'">
            <TagChipsInput
                :model-value="model.tags"
                :suggestions="suggestions"
                :describe="describe"
                :max-tags="4"
                placeholder="选择 1~4 个目标"
                input-label="出题目标"
                @update:model-value="patch({ tags: $event })"
            />
            <AnriSelector
                v-if="model.tags.length > 1 && kind !== 'click'"
                :model-value="model.match"
                :options="matchOptions"
                variant="text"
                @update:model-value="patch({ match: $event as ChallengeTarget['match'] })"
            />
        </template>
        <CompactSelect
            v-else
            :model-value="model.dimension"
            :options="dimensions"
            label="维度"
            placeholder="选择维度"
            @update:model-value="patch({ dimension: $event })"
        />
    </div>
</template>
