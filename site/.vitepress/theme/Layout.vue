<script setup lang="ts">
import DefaultTheme from 'vitepress/theme-without-fonts';
import { useData, withBase } from 'vitepress';
import Home from './Home.vue';
import Icon from './Icon.vue';

const { frontmatter, theme } = useData();
</script>

<template>
	<DefaultTheme.Layout>
		<template #home-hero-before><Home v-if="frontmatter.home" /></template>
		<template #nav-bar-content-after>
			<a class="kb-support" :href="withBase(theme.support.link)" :aria-label="theme.support.text"><Icon name="heart" /><span>{{ theme.support.text }}</span></a>
		</template>
		<template #nav-screen-content-after>
			<a class="kb-button kb-support-screen" :href="withBase(theme.support.link)"><Icon name="heart" />{{ theme.support.text }}</a>
		</template>
	</DefaultTheme.Layout>
</template>
