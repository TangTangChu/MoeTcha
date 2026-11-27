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
