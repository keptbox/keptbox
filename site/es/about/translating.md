# Ayuda a traducir

KeptBox habla diez idiomas: inglés, turco, español, alemán, francés, portugués, chino, japonés, ruso y árabe. Salvo el inglés y el turco de la aplicación, las traducciones las hizo una máquina. Si algo suena raro en tu idioma, tú eres la persona indicada para arreglarlo, y no hace falta saber programar.

## Una frase en este sitio {#a-sentence-on-this-site}

Abre la página en tu idioma y elige **Sugerir un cambio en esta página** al pie. GitHub abrirá el texto. Cámbialo y envíalo con el botón verde.

## La aplicación web y la aplicación de Android {#the-web-app-and-the-android-app}

Sus textos están en archivos con una línea para cada texto, con el inglés a la izquierda y tu idioma a la derecha:

```json
"Move to trash": "In den Papierkorb",
```

- [La aplicación web y los textos que comparten ambas aplicaciones](https://github.com/keptbox/keptbox/tree/main/web/src/lib/i18n)
- [Los textos que solo tiene la aplicación de Android](https://github.com/keptbox/keptbox/tree/main/mobile/i18n)

Deja tal cual lo que va entre llaves, como `{n}` o `{name}`: ahí van números y nombres. Mantén cada texto con una longitud parecida a la del inglés para que quepa en su botón.

## Un idioma nuevo {#a-new-language}

[Abre una incidencia](https://github.com/keptbox/keptbox/issues) y dinos cuál. Nosotros preparamos los archivos y tú traduces.
