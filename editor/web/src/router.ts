import { createRouter, createWebHistory } from "vue-router";

import { pack, savePack } from "./stores/pack";
import { askDiscard } from "./stores/ui";
import ClickImagesView from "./views/ClickImagesView.vue";
import ComposeView from "./views/ComposeView.vue";
import GridImagesView from "./views/GridImagesView.vue";
import PackListView from "./views/PackListView.vue";
import PackSettingsView from "./views/PackSettingsView.vue";
import TagsView from "./views/TagsView.vue";

export const router = createRouter({
    history: createWebHistory(),
    routes: [
        { path: "/", name: "packs", component: PackListView },
        { path: "/p/:id/settings", name: "settings", component: PackSettingsView, props: true },
        { path: "/p/:id/tags", name: "tags", component: TagsView, props: true },
        { path: "/p/:id/grid", name: "grid", component: GridImagesView, props: true },
        { path: "/p/:id/click", name: "click", component: ClickImagesView, props: true },
        { path: "/p/:id/compose", name: "compose", component: ComposeView, props: true },
        { path: "/:pathMatch(.*)*", redirect: "/" },
    ],
});

router.beforeEach(async (to) => {
    if (!pack.dirty) return true;
    const samePack = typeof to.params.id === "string" && to.params.id === pack.id;
    if (samePack) return true;

    const choice = await askDiscard("存在未保存修改", "当前素材包有未保存的修改，要先保存吗？");
    if (choice === "cancel") return false;
    if (choice === "save") {
        const saved = await savePack();
        if (!saved) return false;
    }
    return true;
});

router.afterEach((to) => {
    const titles: Record<string, string> = {
        packs: "素材包",
        settings: "包设置",
        tags: "标签",
        grid: "Grid 图片",
        click: "Click 图片",
        compose: "合成网格图",
    };
    const name = typeof to.name === "string" ? (titles[to.name] ?? "") : "";
    document.title = name ? `${name} · MoeTcha 素材编辑器` : "MoeTcha 素材编辑器";
});
