<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from "vue";

const svgRef = ref<SVGSVGElement | null>(null);
const isPaused = ref(false);

function syncAnimationState(): void {
    const hidden = document.hidden;
    isPaused.value = hidden;

    const svg = svgRef.value;
    if (!svg) return;
    if (hidden) svg.pauseAnimations();
    else svg.unpauseAnimations();
}

onMounted(() => {
    document.addEventListener("visibilitychange", syncAnimationState);
    syncAnimationState();
});

onBeforeUnmount(() => {
    document.removeEventListener("visibilitychange", syncAnimationState);
});
</script>

<template>
    <div class="pointer-events-none fixed inset-0 z-0 opacity-70 dark:opacity-20" aria-hidden="true">
        <svg
            ref="svgRef"
            class="absolute inset-0 h-full w-full"
            xmlns="http://www.w3.org/2000/svg"
            preserveAspectRatio="none"
            aria-hidden="true"
        >
            <defs>
                <pattern
                    id="gridPattern"
                    width="100"
                    height="100"
                    patternUnits="userSpaceOnUse"
                    patternTransform="rotate(45)"
                >
                    <line
                        x1="0"
                        y1="50"
                        x2="100"
                        y2="50"
                        stroke="#b7eb8f"
                        stroke-width="1.5"
                        stroke-dasharray="4, 4"
                        opacity="0.6"
                    />
                    <line
                        x1="50"
                        y1="0"
                        x2="50"
                        y2="100"
                        stroke="#b7eb8f"
                        stroke-width="1.5"
                        stroke-dasharray="4, 4"
                        opacity="0.6"
                    />
                    <path d="M47,50 L53,50 M50,47 L50,53" stroke="#b7eb8f" stroke-width="1.5" opacity="0.8" />
                </pattern>
            </defs>
            <rect width="100%" height="100%" fill="url(#gridPattern)" />

            <g class="wave-container">
                <path fill="none" stroke="#ffb6c1" stroke-width="4" stroke-dasharray="10, 8" opacity="0.6">
                    <animate
                        attributeName="d"
                        dur="12s"
                        calcMode="spline"
                        keySplines="0.4 0 0.6 1; 0.4 0 0.6 1"
                        keyTimes="0; 0.5; 1"
                        repeatCount="indefinite"
                        values="
                            M-100,700 Q500,550 1100,700 T2300,700 T3500,700 T4700,700;
                            M-100,700 Q500,850 1100,700 T2300,700 T3500,700 T4700,700;
                            M-100,700 Q500,550 1100,700 T2300,700 T3500,700 T4700,700
                        "
                    />
                </path>

                <path fill="none" stroke="#ffb6c1" stroke-width="4" stroke-dasharray="10, 8" opacity="0.4">
                    <animate
                        attributeName="d"
                        dur="15s"
                        calcMode="spline"
                        keySplines="0.4 0 0.6 1; 0.4 0 0.6 1"
                        keyTimes="0; 0.5; 1"
                        repeatCount="indefinite"
                        values="
                            M-100,700 Q500,850 1100,700 T2300,700 T3500,700 T4700,700;
                            M-100,700 Q500,550 1100,700 T2300,700 T3500,700 T4700,700;
                            M-100,700 Q500,850 1100,700 T2300,700 T3500,700 T4700,700
                        "
                    />
                </path>
            </g>
        </svg>

        <div class="sakura-layer" :class="{ 'is-paused': isPaused }">
            <div class="sakura s1 text-2xl text-primary opacity-60">✿</div>
            <div class="sakura s2 text-3xl text-secondary opacity-60">✿</div>
            <div class="sakura s3 text-xl text-tertiary opacity-60">✿</div>
            <div class="sakura s4 text-4xl text-[#a3e4b7] opacity-60">✿</div>
            <div class="sakura s5 text-2xl text-primary opacity-60">✿</div>
            <div class="sakura s6 text-3xl text-secondary opacity-60">✿</div>
            <div class="sakura s7 text-xl text-tertiary opacity-60">✿</div>
            <div class="sakura s8 text-2xl text-[#a3e4b7] opacity-60">✿</div>
            <div class="sakura s9 text-3xl text-primary opacity-60">✿</div>
            <div class="sakura s10 text-2xl text-secondary opacity-60">✿</div>
            <div class="sakura s11 text-4xl text-tertiary opacity-60">✿</div>
            <div class="sakura s12 text-3xl text-[#a3e4b7] opacity-60">✿</div>
            <div class="sakura s13 text-2xl text-primary opacity-60">✿</div>
            <div class="sakura s14 text-xl text-secondary opacity-60">✿</div>
            <div class="sakura s15 text-3xl text-tertiary opacity-60">✿</div>
        </div>
    </div>
</template>

<style scoped>
.sakura-layer {
    position: absolute;
    inset: 0;
    pointer-events: none;
    overflow: hidden;
}

.sakura-layer.is-paused .sakura {
    animation-play-state: paused;
}

.sakura {
    position: absolute;
    will-change: transform, opacity;
    animation: sakura-fly linear infinite;
    bottom: -20%;
    left: -20%;
}

.s1 {
    left: -10%;
    bottom: 10%;
    animation-duration: 22s;
    animation-delay: 0s;
}
.s2 {
    left: 10%;
    bottom: -10%;
    animation-duration: 26s;
    animation-delay: -5s;
}
.s3 {
    left: 30%;
    bottom: -5%;
    animation-duration: 20s;
    animation-delay: -12s;
}
.s4 {
    left: 50%;
    bottom: -15%;
    animation-duration: 30s;
    animation-delay: -8s;
}
.s5 {
    left: 70%;
    bottom: -10%;
    animation-duration: 24s;
    animation-delay: -18s;
}
.s6 {
    left: 90%;
    bottom: -20%;
    animation-duration: 28s;
    animation-delay: -3s;
}
.s7 {
    left: -5%;
    bottom: 30%;
    animation-duration: 23s;
    animation-delay: -15s;
}
.s8 {
    left: 15%;
    bottom: 40%;
    animation-duration: 27s;
    animation-delay: -9s;
}
.s9 {
    left: 35%;
    bottom: 20%;
    animation-duration: 21s;
    animation-delay: -2s;
}
.s10 {
    left: 55%;
    bottom: 50%;
    animation-duration: 29s;
    animation-delay: -21s;
}
.s11 {
    left: 75%;
    bottom: 30%;
    animation-duration: 25s;
    animation-delay: -11s;
}
.s12 {
    left: -15%;
    bottom: 60%;
    animation-duration: 26s;
    animation-delay: -7s;
}
.s13 {
    left: 25%;
    bottom: 70%;
    animation-duration: 22s;
    animation-delay: -16s;
}
.s14 {
    left: 45%;
    bottom: 80%;
    animation-duration: 19s;
    animation-delay: -4s;
}
.s15 {
    left: 65%;
    bottom: 60%;
    animation-duration: 28s;
    animation-delay: -13s;
}

@keyframes sakura-fly {
    0% {
        transform: translate3d(0, 0, 0) rotate(0deg);
        opacity: 0;
    }
    10% {
        opacity: 0.8;
    }
    90% {
        opacity: 0.8;
    }
    100% {
        transform: translate3d(120vw, -120vh, 0) rotate(360deg);
        opacity: 0;
    }
}

@media (prefers-reduced-motion: reduce) {
    .sakura {
        animation: none;
        opacity: 0;
    }
}
</style>
