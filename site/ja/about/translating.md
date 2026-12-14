# 翻訳に協力する

KeptBox は英語、トルコ語、スペイン語、ドイツ語、フランス語、ポルトガル語、中国語、日本語、ロシア語、アラビア語の 10 言語に対応しています。英語とアプリのトルコ語以外は機械翻訳で作られています。お使いの言語で不自然に感じる箇所があれば、ぜひ直してみてください。プログラミングの知識は必要ありません。

## このサイトの文章を直す {#a-sentence-on-this-site}

お使いの言語でページを開き、ページ下部にある **このページの修正を提案** を選びます。GitHub で文章が開くので、修正して緑色のボタンから送信してください。

## Web アプリと Android アプリ {#the-web-app-and-the-android-app}

アプリの文言は、左側に英語、右側に訳文を 1 行ずつ並べたファイルに入っています。

```json
"Move to trash": "In den Papierkorb",
```

- [Web アプリと両アプリ共通の文言](https://github.com/keptbox/keptbox/tree/main/web/src/lib/i18n)
- [Android アプリのみの文言](https://github.com/keptbox/keptbox/tree/main/mobile/i18n)

`{n}` や `{name}` のように波括弧で囲まれた部分は、数字や名前が入る場所なのでそのまま残してください。ボタンに収まるよう、訳文の長さも英語と同じくらいに保つのが目安です。

## 新しい言語を追加する {#a-new-language}

[Issue を開いて](https://github.com/keptbox/keptbox/issues)希望の言語をお知らせください。こちらでファイルを用意しますので、翻訳をお願いします。
