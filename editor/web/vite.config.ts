import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";
import tailwindcss from "@tailwindcss/vite";

// anri-ui 以未编译的 TS/Vue 源码分发，必须排除预构建并去重 vue，
// 否则会出现双 Vue 实例或样式丢失。
export default defineConfig({
    plugins: [vue(), tailwindcss()],
    base: "/",
    optimizeDeps: {
        exclude: ["anri-ui"],
    },
    resolve: {
        dedupe: ["vue"],
    },
    server: {
        port: 5173,
        proxy: {
            "/api": {
                target: "http://127.0.0.1:8081",
                changeOrigin: false,
            },
        },
    },
    build: {
        outDir: "dist",
        emptyOutDir: true,
    },
});
