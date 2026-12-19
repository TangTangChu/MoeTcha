export interface TagDef {
    name: string;
    similar: string[];
    /** 从属标签：命中本标签的 Grid 图视为同时具有这些标签（如 双马尾→长发）；旧包缺省视为未填 */
    implies?: string[];
}

export interface GridConfig {
    size: number;
    correct_min: number;
    correct_max: number;
    question: string;
}

export interface ClickConfig {
    question: string;
    count: number;
}

export interface GridImageMeta {
    file: string;
    tags: string[];
    /** 作品来源标注（ACG 原作等）；旧包缺省视为未填 */
    work?: string;
    /** 角色名，每张图只有一个角色；与作品一样作为伪标签参与 Grid 出题 */
    character?: string;
}

/** 出题目标约束，与 /challenge 的查询参数同义；tag 与 tags 二选一，dimension 只在没有目标时可用。 */
export interface ChallengeTargetRequest {
    tag?: string;
    tags?: string[];
    match?: "any" | "all";
    negate?: boolean;
    dimension?: string;
}

export interface PreviewRequest extends ChallengeTargetRequest {
    kind: "grid" | "click" | "random";
    difficulty?: string;
}

export type GridFit = "cover" | "contain" | "stretch";
export type GridLabelPosition = "top_left" | "top_right" | "bottom_left" | "bottom_right" | "center";
export type GridFormat = "webp" | "png" | "jpeg";

/** 网格合成的请求体，与线上 /grid/generate 一致；缺省或 0 值的字段由服务端取默认值。 */
export interface GridGenerateRequest extends ChallengeTargetRequest {
    exclude_image_ids?: string[];
    image_count?: number;
    correct_count?: number;
    image_ids?: string[];
    correct_image_ids?: string[];
    difficulty?: string;
    rows?: number;
    columns?: number;
    tile_width?: number;
    tile_height?: number;
    tile_radius?: number;
    gap?: number;
    padding?: number;
    fit?: GridFit;
    background?: string;
    show_labels?: boolean;
    label_scale?: number;
    label_position?: GridLabelPosition;
    label_color?: string;
    label_background?: string;
    format?: GridFormat;
    quality?: number;
    shuffle?: boolean;
    seed?: number;
    apply_renderer?: boolean;
}

export interface GridGenerateTile {
    number: number;
    image_id: string;
    file: string;
    tags: string[];
    work?: string;
    character?: string;
    correct: boolean;
    x: number;
    y: number;
    width: number;
    height: number;
}

export interface GridGenerateResult {
    id: string;
    asset_key: string;
    asset_url: string;
    content_type: string;
    expires_at: string;
    tag: string;
    tag_display: string;
    tags: string[];
    negate: boolean;
    question: string;
    difficulty: string;
    seed: number;
    width: number;
    height: number;
    format: string;
    tiles: GridGenerateTile[];
}

export interface Region {
    tag: string;
    x: number;
    y: number;
    width: number;
    height: number;
}

export interface ClickImageMeta {
    file: string;
    regions: Region[];
    /** 作品来源标注（ACG 原作等）；旧包缺省视为未填 */
    work?: string;
}

/** meta.json 的结构化视图；未知顶层字段由服务端原样保留，故允许索引签名。 */
export interface Meta {
    pack_name: string;
    author?: string;
    version?: string;
    description?: string;
    tag_defs: Record<string, TagDef>;
    /** 维度分组：组名 → 组内标签（发色 → [紫发,金发]）；组内标签互为相似干扰源，并可作为出题维度 */
    tag_groups?: Record<string, string[]>;
    grid?: GridConfig;
    click?: ClickConfig;
    grid_images: GridImageMeta[];
    click_images: ClickImageMeta[];
    [key: string]: unknown;
}

export interface IssueTarget {
    kind?: "pack" | "grid" | "click" | "tag";
    file?: string;
    tag?: string;
    index?: number;
}

export interface Issue {
    scope: string;
    code: string;
    message: string;
    target?: IssueTarget;
}

export interface ImageFile {
    name: string;
    bytes: number;
    width: number;
    height: number;
    updated_at: string;
}

export interface PackData {
    id: string;
    meta: Meta;
    files: ImageFile[];
    issues: Issue[];
    updated_at: string;
    total_bytes: number;
}

export interface PackSummary {
    id: string;
    pack_name: string;
    grid_images: number;
    click_images: number;
    tags: number;
    dangling_tags: number;
    issues: number;
    updated_at: string;
    broken?: string;
}

export interface Overview {
    version: string;
    packs_dir: string;
    packs: number;
    token_required: boolean;
    max_upload_mb: number;
    difficulty: string;
    preview: boolean;
}

export interface IndexerCounts {
    packs: number;
    grid_images: number;
    grid_tags: number;
    click_images: number;
    click_tags: number;
}

export interface InspectResult {
    loadable: boolean;
    error?: string;
    counts?: IndexerCounts;
    issues: Issue[];
}

export interface PreviewGridImage {
    asset_key: string;
    image_id: string;
    /** 源图文件名（meta 中的 file），用于跳转到对应图片 */
    file: string;
    correct: boolean;
}

export interface PreviewGrid {
    images: PreviewGridImage[];
    correct_numbers: number[];
}

export interface PreviewClick {
    asset_key: string;
    image_id: string;
    /** 源图文件名（meta 中的 file），用于跳转到对应图片 */
    file: string;
    required: number;
    regions: Region[];
}

export interface PreviewResult {
    type: "grid" | "click";
    question: string;
    tag: string;
    expires_at: string;
    grid?: PreviewGrid;
    click?: PreviewClick;
}

export interface ValidateResult {
    ok: boolean;
    issues: Issue[];
}
