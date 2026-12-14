# 帮助翻译

KeptBox 支持十种语言：英语、土耳其语、西班牙语、德语、法语、葡萄牙语、中文、日语、俄语和阿拉伯语。除了英语以及应用内的土耳其语外，其余翻译都由机器生成。如果你发现你的语言里有哪些地方读起来不太顺口，你就能帮上忙，而且完全不需要会编程。

## 修改本站上的句子 {#a-sentence-on-this-site}

打开你所用语言的页面，点击页面底部的**为此页提出修改建议**。GitHub 会打开对应的文本文件，改好后点击绿色按钮提交即可。

## 网页应用和安卓应用 {#the-web-app-and-the-android-app}

应用里的文字保存在文本文件中，每行对应一条，左边是英文，右边是译文：

```json
"Move to trash": "In den Papierkorb",
```

- [网页应用以及两个应用共用的文本](https://github.com/keptbox/keptbox/tree/main/web/src/lib/i18n)
- [仅安卓应用使用的文本](https://github.com/keptbox/keptbox/tree/main/mobile/i18n)

花括号里的内容请保持原样，比如 `{n}` 或 `{name}`，程序会在那里填入数字或名称。译文长度尽量与英文相近，以免在按钮上放不下。

## 添加新语言 {#a-new-language}

[提交一个 issue](https://github.com/keptbox/keptbox/issues) 告诉我们你想添加哪种语言。我们会准备好文件，再交给你来翻译。
