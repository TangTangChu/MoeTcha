import { computed } from "vue";

import type { Meta } from "../api/types";

export interface TagUsage {
    key: string;
    defined: boolean;
    gridCount: number;
    clickCount: number;
    similarCount: number;
    impliesCount: number;
    gridFiles: string[];
    clickFiles: string[];
    similarFrom: string[];
    unused: boolean;
}

/** 标签建议的维度分组视图；name 为空表示未分组。 */
export interface TagSuggestionGroup {
    name: string;
    keys: string[];
}

/**
 * 标签引用索引：key 集合 = 已定义 ∪ 图片引用 ∪ 相似引用 ∪ 从属引用，
 * 计数按图片与区域去重。维度分组不产生引用（组员可以未定义），
 * 通过 groupOwner 单独暴露归属关系。
 */
export function useTagIndex(meta: () => Meta) {
    const usages = computed<TagUsage[]>(() => {
        const current = meta();
        const gridFiles = new Map<string, string[]>();
        const clickFiles = new Map<string, string[]>();
        const similarFrom = new Map<string, string[]>();
        const impliesFrom = new Map<string, string[]>();

        for (const image of current.grid_images) {
            const seen = new Set<string>();
            for (const raw of image.tags) {
                const key = raw.trim();
                if (!key || seen.has(key)) continue;
                seen.add(key);
                const list = gridFiles.get(key) ?? [];
                list.push(image.file);
                gridFiles.set(key, list);
            }
        }

        for (const image of current.click_images) {
            const seen = new Set<string>();
            for (const region of image.regions) {
                const key = region.tag.trim();
                if (!key || seen.has(key)) continue;
                seen.add(key);
                const list = clickFiles.get(key) ?? [];
                list.push(image.file);
                clickFiles.set(key, list);
            }
        }

        for (const [key, def] of Object.entries(current.tag_defs ?? {})) {
            for (const raw of def.similar ?? []) {
                const similar = raw.trim();
                if (!similar) continue;
                const list = similarFrom.get(similar) ?? [];
                list.push(key);
                similarFrom.set(similar, list);
            }
            for (const raw of def.implies ?? []) {
                const implied = raw.trim();
                if (!implied) continue;
                const list = impliesFrom.get(implied) ?? [];
                list.push(key);
                impliesFrom.set(implied, list);
            }
        }

        const defined = new Set<string>(Object.keys(current.tag_defs ?? {}));
        const allKeys = new Set<string>([
            ...defined,
            ...gridFiles.keys(),
            ...clickFiles.keys(),
            ...similarFrom.keys(),
            ...impliesFrom.keys(),
        ]);
        const result: TagUsage[] = [];
        for (const key of allKeys) {
            const grid = gridFiles.get(key) ?? [];
            const click = clickFiles.get(key) ?? [];
            const similar = similarFrom.get(key) ?? [];
            const implied = impliesFrom.get(key) ?? [];
            const isDefined = defined.has(key);
            result.push({
                key,
                defined: isDefined,
                gridCount: grid.length,
                clickCount: click.length,
                similarCount: similar.length,
                impliesCount: implied.length,
                gridFiles: grid,
                clickFiles: click,
                similarFrom: similar,
                unused:
                    isDefined &&
                    grid.length === 0 &&
                    click.length === 0 &&
                    similar.length === 0 &&
                    implied.length === 0,
            });
        }
        result.sort((a, b) => (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
        return result;
    });

    const map = computed(() => {
        const index = new Map<string, TagUsage>();
        for (const usage of usages.value) index.set(usage.key, usage);
        return index;
    });

    const definedUsages = computed(() => usages.value.filter((usage) => usage.defined));

    /** 已定义 key，按引用热度降序——标签输入的建议列表用这个顺序。 */
    const definedKeys = computed(() =>
        [...definedUsages.value]
            .sort((a, b) => {
                const diff = usageWeight(b) - usageWeight(a);
                return diff !== 0 ? diff : a.key < b.key ? -1 : 1;
            })
            .map((usage) => usage.key),
    );

    /** 标签 → 所属维度组名；不在任何组内时无条目。 */
    const groupOwner = computed(() => {
        const owner = new Map<string, string>();
        for (const [group, tags] of Object.entries(meta().tag_groups ?? {})) {
            for (const tag of tags) {
                if (tag.trim()) owner.set(tag, group);
            }
        }
        return owner;
    });

    /** 建议列表的维度分组视图：维度组按 tag_groups 定义顺序在前，未分组的归入 "" 组排最后。 */
    const groupedSuggestions = computed<TagSuggestionGroup[]>(() => {
        const owner = groupOwner.value;
        const buckets = new Map<string, string[]>();
        for (const key of definedKeys.value) {
            const group = owner.get(key) ?? "";
            const bucket = buckets.get(group) ?? [];
            bucket.push(key);
            buckets.set(group, bucket);
        }
        const defined = Object.keys(meta().tag_groups ?? {}).filter((group) => buckets.has(group));
        return [...defined, ""]
            .filter((group) => (buckets.get(group) ?? []).length > 0)
            .map((group) => ({ name: group, keys: buckets.get(group) ?? [] }));
    });

    const danglingKeys = computed(() => usages.value.filter((usage) => !usage.defined).map((usage) => usage.key));
    const unusedKeys = computed(() => usages.value.filter((usage) => usage.unused).map((usage) => usage.key));

    function usageWeight(usage: TagUsage): number {
        return usage.gridCount + usage.clickCount + usage.similarCount;
    }

    return { usages, map, definedKeys, groupedSuggestions, groupOwner, danglingKeys, unusedKeys };
}
