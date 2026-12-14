import DefaultTheme from 'vitepress/theme-without-fonts';
import '@fontsource-variable/inter';
import AskAI from './AskAI.vue';
import Gallery from './Gallery.vue';
import Layout from './Layout.vue';
import Share from './Share.vue';
import Shot from './Shot.vue';
import './style.css';
import './home.css';
import type { Theme } from 'vitepress';

export default {
	extends: DefaultTheme,
	Layout,
	enhanceApp({ app }) {
		app.component('AskAI', AskAI);
		app.component('Gallery', Gallery);
		app.component('Share', Share);
		app.component('Shot', Shot);
	}
} satisfies Theme;
