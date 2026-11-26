import { reactive } from "vue";

import { ApiError, api } from "../api/client";
import type { Overview, PackSummary } from "../api/types";
import { notify, ui } from "./ui";

export const catalog = reactive({
    packs: [] as PackSummary[],
    overview: null as Overview | null,
    loading: false,
    error: "",
    creating: false,
});

export async function refreshOverview(): Promise<void> {
    try {
        catalog.overview = await api.overview();
        ui.tokenRequired = catalog.overview.token_required;
    } catch (err) {
        if (err instanceof ApiError && err.code === "UNAUTHORIZED") {
            ui.tokenRequired = true;
            return;
        }
        catalog.error = (err as Error).message;
    }
}

export async function refreshPacks(): Promise<void> {
    catalog.loading = true;
    catalog.error = "";
    try {
        catalog.packs = await api.listPacks();
    } catch (err) {
        if (err instanceof ApiError && err.code === "UNAUTHORIZED") {
            ui.tokenRequired = true;
            return;
        }
        catalog.error = (err as Error).message;
    } finally {
        catalog.loading = false;
    }
}

export async function createPack(id: string): Promise<string | null> {
    catalog.creating = true;
    try {
        const data = await api.createPack(id);
        await refreshPacks();
        notify(`已创建素材包 ${data.id}`);
        return data.id;
    } catch (err) {
        notify((err as Error).message);
        return null;
    } finally {
        catalog.creating = false;
    }
}

export async function deletePack(id: string): Promise<boolean> {
    try {
        await api.deletePack(id);
        await refreshPacks();
        notify(`已删除素材包 ${id}`);
        return true;
    } catch (err) {
        notify((err as Error).message);
        return false;
    }
}
