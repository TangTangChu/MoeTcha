import { computed } from "vue";

import type { TagSuggestionGroup } from "./useTagIndex";

export interface SuggestionItem {
    key: string;
    /** 键盘导航用的全局序号，跨分组连续。 */
    index: number;
}

export interface SuggestionGroup {
    name: string;
    keys: SuggestionItem[];
}

/** 候选下拉的数据来源：扁平候选，或按维度分组的候选（提供分组时优先）。 */
export interface SuggestionSource {
    suggestions: string[];
    groupedSuggestions?: TagSuggestionGroup[];
}

const maxSuggestions = 80;

/**
 * 把候选整理成下拉的渲染模型：扁平候选退化为单个无名组。
 * accept 返回 false 的候选不出现（已选中的标签或输入框当前的值），超过上限的候选截断。
 */
export function useSuggestionGroups(source: SuggestionSource, accept: (key: string) => boolean) {
    const dropdown = computed<SuggestionGroup[]>(() => {
        const take = (keys: string[], budget: number) => keys.filter(accept).slice(0, budget);
        if (source.groupedSuggestions) {
            const groups: SuggestionGroup[] = [];
            let count = 0;
            let index = 0;
            for (const group of source.groupedSuggestions) {
                if (count >= maxSuggestions) break;
                const keys = take(group.keys, maxSuggestions - count);
                if (keys.length === 0) continue;
                count += keys.length;
                groups.push({ name: group.name, keys: keys.map((key) => ({ key, index: index++ })) });
            }
            return groups;
        }
        return [
            { name: "", keys: take(source.suggestions, maxSuggestions).map((key, index) => ({ key, index })) },
        ];
    });
    const flat = computed(() => dropdown.value.flatMap((group) => group.keys.map((item) => item.key)));
    return { dropdown, flat };
}
