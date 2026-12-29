# La caja fuerte

La caja fuerte es para esos pocos archivos que nadie más debería leer, ni siquiera quien administra el servidor. Se cifran en tu
navegador, en tu teléfono o en tu ordenador antes de enviarse. El servidor no ve ni sus nombres ni lo que contienen.

<Shot name="vault" alt="La caja fuerte abierta" />

## Crearla {#make-one}

1. Abre **Caja fuerte**. En un navegador, esto requiere la dirección `https://` de tu servidor.
2. Elige una contraseña de al menos 10 caracteres. Usa una distinta de la de tu cuenta.
3. **Guarda la clave de recuperación.** Solo se muestra una vez y es la única forma de entrar si olvidas la contraseña. Guárdala en algún sitio
   que no sea este servidor.

Si pierdes tanto la contraseña como la clave de recuperación, los archivos se pierden para siempre. Nadie podrá abrirlos por ti.

## Usarla {#use-it}

- La caja fuerte se abre con su contraseña, o con una clave de acceso o tu huella una vez que lo hayas activado.
- Las fotos y las películas se abren en el mismo visor que en todo lo demás. En la aplicación una película también se reproduce en una ventana pequeña o en
  segundo plano, y el teléfono entonces solo dice que se está reproduciendo algo de la caja fuerte, no qué.
- **Lo que eliminas ahí desaparece.** No va a la papelera, donde nadie podría abrirlo.
- Al mover un archivo dentro, se cifra y luego se eliminan el original y sus versiones. Las copias anteriores, como las de una copia de seguridad, quedan tal como
  estaban: queda protegido a partir de ahora, no hacia atrás.
- En un navegador puedes soltar una carpeta entera sobre la caja fuerte abierta, o elegir una con **Subir carpeta**. ¿Se detuvo a medias? Añade la misma carpeta
  otra vez: lo que ya está allí no se envía dos veces.
- Un teléfono puede [hacer copia de carpetas](/use/phone-backup) en la caja fuerte mientras está bloqueada. Así puede añadir archivos, pero no
  leerlos. Un ordenador puede hacer lo mismo con [el programa de escritorio](/use/computer#into-the-vault). Si se pierde el teléfono o el ordenador, quítalo de la
  lista en **Dispositivos**. Uno que no esté en la lista, o que conozca otra caja fuerte distinta de la que hay en tu servidor, no envía nada hasta que escribas la
  contraseña de la caja fuerte en él.
- En la aplicación puedes elegir que la caja fuerte se abra **solo en la aplicación**. Un servidor comprometido podría cambiar la página web
  que te pide la contraseña; la aplicación no viene del servidor.

## Qué sigue viendo el servidor {#what-the-server-still-sees}

Cuántos archivos hay, cuánto ocupan y cuándo cambiaron.

## Cómo está protegida {#how-it-is-protected}

Cada archivo tiene su propia clave y se cifra con AES-256-GCM. La clave para todos ellos solo se desbloquea con la contraseña de tu caja fuerte (Argon2id) o con tu clave de recuperación, y
ambas permanecen contigo. [El diseño completo](https://github.com/keptbox/keptbox/blob/main/docs/adr/0017-vault.md) y
[nuestra propia revisión](https://github.com/keptbox/keptbox/blob/main/docs/reviews/2026-11-vault-review.md) son públicos, así que cualquiera puede comprobarlos.

Como con todo lo que no podrías reemplazar, guarda una segunda copia de lo que hay en la caja fuerte.
