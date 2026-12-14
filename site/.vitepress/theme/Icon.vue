<script setup lang="ts">
// Icons of Lucide (lucide.dev, ISC), the same as in the web app.
import icons from './icons.json';
defineProps<{ name: keyof typeof icons }>();
</script>

<template>
	<!-- eslint-disable-next-line vue/no-v-html: our own file -->
	<svg class="icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" v-html="icons[name]" />
</template>
