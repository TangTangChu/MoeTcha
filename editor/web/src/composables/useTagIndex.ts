import { computed } from "vue";

import type { Meta } from "../api/types";

export interface TagUsage {
    key: string;
    defined: boolean;
    gridCount: number;
    clickCount: number;
    similarCount: number;
    gridFiles: string[];
    clickFiles: string[];
    similarFrom: string[];
    unused: boolean;
}

/**
 * 标签引用索引：key 集合 = 已定义 ∪ 图片引用 ∪ 相似引用，
 * 计数按图片与区域去重。
 */
export function useTagIndex(meta: () => Meta) {
    const usages = computed<TagUsage[]>(() => {
        const current = meta();
        const gridFiles = new Map<string, string[]>();
        const clickFiles = new Map<string, string[]>();
        const similarFrom = new Map<string, string[]>();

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

        const defined = new Set<string>();
        for (const [key, def] of Object.entries(current.tag_defs ?? {})) {
            defined.add(key);
            for (const raw of def.similar ?? []) {
                const similar = raw.trim();
                if (!similar) continue;
                const list = similarFrom.get(similar) ?? [];
                list.push(key);
                similarFrom.set(similar, list);
            }
        }

        const allKeys = new Set<string>([...defined, ...gridFiles.keys(), ...clickFiles.keys(), ...similarFrom.keys()]);
        const result: TagUsage[] = [];
        for (const key of allKeys) {
            const grid = gridFiles.get(key) ?? [];
            const click = clickFiles.get(key) ?? [];
            const similar = similarFrom.get(key) ?? [];
            const isDefined = defined.has(key);
            result.push({
                key,
                defined: isDefined,
                gridCount: grid.length,
                clickCount: click.length,
                similarCount: similar.length,
                gridFiles: grid,
                clickFiles: click,
                similarFrom: similar,
                unused: isDefined && grid.length === 0 && click.length === 0 && similar.length === 0,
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

    const danglingKeys = computed(() => usages.value.filter((usage) => !usage.defined).map((usage) => usage.key));
    const unusedKeys = computed(() => usages.value.filter((usage) => usage.unused).map((usage) => usage.key));

    function usageWeight(usage: TagUsage): number {
        return usage.gridCount + usage.clickCount + usage.similarCount;
    }

    return { usages, map, definedKeys, danglingKeys, unusedKeys };
}
