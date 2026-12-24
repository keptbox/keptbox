// The README's front picture: My files in a browser with two phones beside it, on a blurred photo.
//   node site/hero.mjs WEB.png PHONE.png PHONE2.png BACKGROUND.jpg OUT.png
// WEB is My files from site/shoot.mjs, the phones are the app's Photos and Home; all of them show the promo library.
import { readFileSync } from 'node:fs';
import { chromium } from '../web/node_modules/@playwright/test/index.mjs';

const [web, phone, second, back, out] = process.argv.slice(2);
const url = (f) => `data:image/${/\.jpe?g$/i.test(f) ? 'jpeg' : 'png'};base64,${readFileSync(f).toString('base64')}`;
const b = await chromium.launch();
const p = await b.newPage({ viewport: { width: 1600, height: 1000 }, deviceScaleFactor: 1.5 });
await p.setContent(`<style>
	body { margin: 0; width: 1600px; height: 1000px; position: relative; overflow: hidden; background: #0b2338; }
	.back { position: absolute; inset: -60px; background: url(${url(back)}) center / cover; filter: blur(26px) saturate(1.25) brightness(.92); }
	.web { position: absolute; left: 70px; top: 62px; width: 1290px; border-radius: 14px; overflow: hidden; background: #fff; box-shadow: 0 40px 90px rgb(0 15 35 / .5), 0 0 0 1px rgb(255 255 255 / .25); }
	.bar { height: 34px; background: #e9edf1; display: flex; align-items: center; gap: 8px; padding-left: 15px; }
	.bar i { width: 11px; height: 11px; border-radius: 50%; }
	img { display: block; width: 100%; }
	.phone { position: absolute; border: 9px solid #0c0e12; border-radius: 38px; overflow: hidden; background: #0c0e12; box-shadow: 0 30px 70px rgb(0 10 25 / .6), 0 0 0 1.5px #4b5563; }
	.phone div { padding-top: 9px; border-radius: 29px; overflow: hidden; }
</style>
<div class="back"></div>
<div class="web"><div class="bar"><i style="background:#ff5f57"></i><i style="background:#febc2e"></i><i style="background:#28c840"></i></div><img src="${url(web)}"></div>
<div class="phone" style="right:40px;top:158px;width:254px"><div style="background:#101113"><img src="${url(second)}"></div></div>
<div class="phone" style="right:196px;top:300px;width:276px"><div style="background:#f3f5f8"><img src="${url(phone)}"></div></div>`);
await p.waitForTimeout(500);
await p.screenshot({ path: out });
await b.close();
