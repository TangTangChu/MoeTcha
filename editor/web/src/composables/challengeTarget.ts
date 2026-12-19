import type { ChallengeTargetRequest, Meta } from "../api/types";

export type TargetMode = "tag" | "tags" | "dimension";
export type TargetKind = "grid" | "click" | "random";

/**
 * 出题目标：tag 为单目标（空串表示随机），tags 为多目标复合，
 * dimension 从该维度的标签池里随机取目标；negate 反转目标语义。
 */
export interface ChallengeTarget {
    mode: TargetMode;
    tag: string;
    tags: string[];
    match: "any" | "all";
    negate: boolean;
    dimension: string;
}

export interface TargetOption {
    value: string;
    label: string;
    hint?: string;
}

export function emptyTarget(): ChallengeTarget {
    return { mode: "tag", tag: "", tags: [], match: "any", negate: false, dimension: "" };
}

/** 转成接口请求里的目标字段；未启用的模式与取默认值的字段不产生键。 */
export function targetRequest(target: ChallengeTarget): ChallengeTargetRequest {
    if (target.mode === "dimension") return { dimension: target.dimension };
    const request: ChallengeTargetRequest = { negate: target.negate || undefined };
    if (target.mode === "tags") {
        request.tags = target.tags;
        if (target.tags.length > 1 && target.match === "all") request.match = "all";
    } else if (target.tag) {
        request.tag = target.tag;
    }
    return request;
}

/**
 * 某种题型下可用的目标：内容标签在前，Grid 侧还包含作品与角色伪标签，
 * 它们用 hint 标明来源，方便与内容标签区分。
 */
export function targetOptions(meta: Meta, kind: TargetKind): TargetOption[] {
    const tags = new Set<string>();
    const pseudo = new Set<string>();
    const works = new Set<string>();
    const characters = new Set<string>();
    if (kind !== "click") {
        for (const image of meta.grid_images) {
            for (const raw of image.tags) {
                const tag = raw.trim();
                if (tag) tags.add(tag);
            }
            const work = image.work?.trim();
            if (work) {
                works.add(work);
                pseudo.add(work);
            }
            const character = image.character?.trim();
            if (character) {
                characters.add(character);
                pseudo.add(character);
            }
        }
    }
    if (kind !== "grid") {
        for (const image of meta.click_images) {
            for (const region of image.regions) {
                const tag = region.tag.trim();
                if (tag) tags.add(tag);
            }
        }
    }
    const sorted = (keys: Set<string>) => [...keys].sort((a, b) => a.localeCompare(b, "zh-CN"));
    return [
        ...sorted(tags)
            .filter((tag) => !pseudo.has(tag))
            .map((tag) => ({ value: tag, label: tag })),
        ...sorted(works).map((work) => ({ value: work, label: work, hint: "作品" })),
        ...sorted(characters).map((name) => ({ value: name, label: name, hint: "角色" })),
    ];
}
