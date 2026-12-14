<script setup lang="ts">
// A picture of the app, in the reader's light or dark. A click opens it in its full size.
import { withBase } from 'vitepress';
defineProps<{ name: string; alt: string; phone?: boolean }>();
</script>

<template>
	<p class="shot" :class="{ phone }">
		<a v-for="look in ['light', 'dark']" :key="look" :class="`on-${look}`" :href="withBase(`/shots/${name}${look === 'dark' ? '-dark' : ''}.webp`)" target="_blank">
			<img :src="withBase(`/shots/${name}${look === 'dark' ? '-dark' : ''}.webp`)" :alt="alt" :width="phone ? 540 : 1920" height="1200" loading="lazy" />
		</a>
	</p>
</template>
