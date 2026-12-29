# La aplicación de Android

<Shot phone name="phone-home" alt="Inicio de la aplicación: espacio libre, últimas fotos y archivos" />

## Instalarla {#install-it}

La aplicación necesita Android 7.0 o posterior.

<p class="buttons">
<a class="kb-button big brand" href="https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk">Descargar para Android</a>
</p>

Abre el archivo en tu teléfono. Android te pedirá una vez permiso para instalar desde tu navegador: concédelo. En un ordenador, [escanea el código](/download) con tu teléfono.

[Obtainium](https://github.com/ImranR98/Obtainium) también puede instalarla y mantenerla al día. La
aplicación también avisa por sí sola cuando sale una versión nueva.

## Iniciar sesión {#sign-in}

Escribe la dirección de tu servidor, tu nombre de usuario y tu contraseña. La dirección es la que abres en un
navegador, con `https://` si lo tienes. Si la dirección no está cifrada, la aplicación te avisa: en casa está bien,
fuera no.

## En casa y fuera {#at-home-and-away}

En casa el teléfono puede llegar al servidor directamente, lo que es mucho más rápido. En la parte superior de *Ajustes* puedes
indicar las dos direcciones: la de casa, como `http://192.168.1.20:8080`, y la de fuera. Con *Automática*, la
aplicación usa la dirección de casa cuando puede. Antes de hacerlo, ese servidor tiene que demostrar que es tuyo, para
que la aplicación no inicie sesión en un equipo desconocido en otra red.

Si solo puedes acceder a tu servidor por [Tailscale](https://tailscale.com), marca **Activar Tailscale cuando sea necesario** en esa misma página.
Si el servidor no responde al abrir KeptBox, la aplicación le pide a Tailscale que se conecte y continúa automáticamente en cuanto se establece la conexión.
KeptBox nunca desactiva Tailscale. Para que esto funcione, necesitas la aplicación de Tailscale en el teléfono.

## Más en la aplicación {#more-in-the-app}

- **En este teléfono** (*Ajustes*): archivos guardados en el teléfono, para abrirlos sin conexión.
- **Bloquear la app** (*Ajustes → Seguridad*): pide tu huella o el bloqueo de pantalla al abrirla.
- **Página inicial** (*Ajustes → Apariencia*): elige qué ver al abrir la aplicación. Puedes elegir Inicio, Mis archivos, todas las fotos y todos los vídeos, solo fotos,
  solo vídeos, álbumes o música. En la barra, un punto junto a Inicio indica que tienes algo pendiente allí.
- **Estilo** e **Inicio** (*Ajustes → Apariencia*): qué aspecto tiene, qué iconos puedes elegir para tus archivos (letras o símbolos) y qué muestra la página de Inicio.
- **Registros** (*Ajustes*): qué ha hecho la aplicación, por si una copia de seguridad o una subida no sale como debería.
