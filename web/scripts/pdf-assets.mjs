// pdf.js fetches these by name while it reads a PDF: fonts that a file does not
// embed, and character maps for Chinese, Japanese and Korean. Without them such
// text comes out blank. They are copied from the pinned package at build time.
import { cpSync, rmSync } from 'node:fs';

const from = 'node_modules/pdfjs-dist';
rmSync('static/pdfjs', { recursive: true, force: true });
for (const folder of ['standard_fonts', 'cmaps', 'wasm']) cpSync(`${from}/${folder}`, `static/pdfjs/${folder}`, { recursive: true });
