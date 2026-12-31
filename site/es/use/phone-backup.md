# Copia de seguridad del teléfono

La aplicación de Android envía tus fotos, vídeos y cualquier carpeta que elijas a tu servidor, incluso cuando está cerrada.

<Shot phone name="phone-backup" alt="La página Copia de seguridad de la aplicación" />

## Activarla {#turn-it-on}

1. En la aplicación, abre *Ajustes → Copia de seguridad*, toca **Fotos y vídeos** y activa **Hacer copia de fotos nuevas**.
2. En **Álbumes de fotos**, elige qué álbumes del teléfono quieres enviar. También pueden convertirse en álbumes en KeptBox. Los vacíos se omiten, a menos que actives **Crear también álbumes vacíos**.
3. Permite que la aplicación pueda **ejecutarse en segundo plano** cuando te lo pida. Muchos teléfonos detienen las aplicaciones para ahorrar batería, y entonces
   las copias solo se hacen mientras la tienes abierta.

Las fotos se envían poco después de hacerlas y esperan a tener Wi-Fi. Con **También con datos móviles** se envían también sin Wi-Fi, y entonces los vídeos
tienen su propio interruptor.

La aplicación no repasa tus álbumes cada vez: le pregunta al teléfono qué hay nuevo y envía solo eso. Si no hay nada nuevo, abrir la aplicación
no inicia nada. Una vez a la semana, mientras el teléfono carga, revisa todas las fotos para asegurarse de que no se ha perdido ninguna.

Una foto que editas en el teléfono se vuelve a enviar. La que se envió antes también se queda en tu servidor.

**Qué fotos se envían**: todas, las que haces desde hoy o las de una fecha que elijas. Las más antiguas se quedan solo en el teléfono. Una foto que envías tú mismo se envía siempre, tenga el tiempo que tenga.

**Carpetas en el servidor**: todo va en una carpeta principal, como *Photos*. Dentro puedes tener una carpeta para cada álbum o ninguna, y
carpetas por año, por mes o por día. También eliges qué va primero: *Photos/Camera/2026* o *Photos/2026/Camera*. La página muestra cómo
quedará. Un álbum puede seguir teniendo su propia carpeta en otro lugar.

Si lo cambias más tarde, la aplicación pregunta si las fotos que ya están en tu servidor también deben moverse y te muestra las carpetas tal como quedarán,
con cuántas fotos irán en cada una. No se borra ni se vuelve a enviar nada, y lo que está en tus álbumes y favoritos se queda ahí. Si dices que no, puedes hacerlo
más tarde en la misma página.

Esto vale también para las fotos que vinieron de Immich. El álbum al que pertenece cada una es el que indica tu teléfono si la tiene, o bien el álbum de
KeptBox en el que está. Una foto que no está en ningún álbum se queda en la carpeta de su año, y la aplicación dice cuántas son.

**Álbumes de fotos** también indican cuánto de cada álbum está respaldado. **Comprobar todo de nuevo** allí busca cada foto en tu servidor y envía lo que falta, también lo que borraste allí.

## Otras carpetas {#other-folders}

**Añadir una carpeta**, en la página Copia de seguridad, sirve para elegir cualquier carpeta del teléfono, como la de las imágenes de WhatsApp. Cada carpeta tiene su
propia tarjeta y, detrás, sus propias opciones: adónde va (**Mis archivos** o la [caja fuerte](/use/vault)), cuándo, si también con datos móviles
y cuántas copias anteriores se conservan.

**Qué se envía** lo decides tú. Una carpeta nueva espera hasta que sales de su página, para que te dé tiempo a elegir:

- **Desde qué fecha**: los archivos modificados por última vez antes de ese día se quedan solo en el teléfono.
- **Subcarpetas**: desactiva las que deben quedarse, *Download* sin *Download/Telegram*, por ejemplo. Una subcarpeta nueva también se envía hasta que la desactives.
- **Excluidos**: archivos ocultos, tipos de archivo, palabras en el nombre y archivos más grandes o más pequeños que un tamaño.

Dejar algo fuera nunca borra lo que ya está en tu servidor.

**Otra hora** da a una carpeta una segunda hora, o más: entre semana a las 23:00 y el fin de semana a las 10:00.

**Ver qué se enviaría** revisa la carpeta sin cambiar nada. Dice cuántos archivos se enviarían y cuánto ocupan, de qué subcarpetas, y por qué
se queda el resto.

**Comparar desde el principio** sirve cuando parece que falta algo en tu servidor. Se busca cada archivo allí, y lo que falta se
vuelve a enviar, también lo que borraste allí. Lo que ya está no se envía dos veces.

Una carpeta que va a la caja fuerte funciona igual: lo que eliminas en la caja fuerte no vuelve por sí solo, y **Comparar desde el principio** lo
vuelve a enviar. Si vacías la caja fuerte por completo, todo se vuelve a enviar.

### Eliminar del teléfono tras enviar {#remove-from-the-phone-after-sending}

Para grabaciones de pantalla, de voz o descargas, una carpeta puede vaciarse sola: **Eliminar tras enviar**, tras un día, una semana o el tiempo que digas. Está
desactivado hasta que lo actives, y Android te pide permiso para esa carpeta.

Antes de borrar un archivo, tu servidor vuelve a leer su propia copia y la compara con la del teléfono. Solo se borra del teléfono lo que es igual y no ha cambiado ni
se ha enviado hace poco. Después tu servidor tendrá la única copia, así que [haz copia del servidor](/run/backups) también.
Si más tarde un archivo nuevo tiene el nombre de uno que se borró, se guarda a su lado como *Recording 1 (2)* y nunca en su lugar.

No puedes activar esto en una carpeta que vaya a la caja fuerte o a una carpeta que alguien comparte contigo.

### Un teléfono nuevo {#a-new-phone}

Tu servidor guarda los ajustes de estas carpetas. En un teléfono nuevo, o tras volver a instalar la aplicación, la página Copia de seguridad te ofrece
configurarlas como estaban. Android no deja entrar a ninguna aplicación en una carpeta por sí sola, así que abres cada una una vez; la aplicación empieza en el sitio correcto. También está en
**Añadir una carpeta**. Las carpetas que van a la caja fuerte no están incluidas: al servidor no se le dice nada de ellas.

Un álbum o una carpeta también pueden ir a una carpeta que alguien de tu servidor comparte contigo: toca adónde va y elige **Compartido conmigo**. Si ya no se comparte contigo, esa parte espera y lo indica.

## Para todas ellas {#for-all-of-them}

Estas opciones están en la página Copia de seguridad, debajo de las carpetas, y cuentan para fotos y carpetas juntas:

- **Límite mensual de datos móviles**: cuánto pueden enviar las copias por datos móviles. Si un archivo superara ese límite, no empieza a enviarse y
  espera a tener Wi-Fi. Elige una cantidad o escribe la tuya, en MB o GB.
- **Solo mientras carga**: todo espera al cargador.
- **Batería**: al 15 por ciento o menos, o mientras el ahorro de batería del teléfono está activado, la copia descansa y sigue sola más tarde.
  En el cargador, o cuando la inicias tú, se ejecuta de todas formas.
- **Copia nocturna**: para la primera grande. La pantalla se oscurece y sigue encendida, se envían varios archivos a la vez, y por la mañana dice qué
  se envió y qué no. Pon el teléfono en su cargador.
- **Resumen semanal**, en **Velocidad y notificaciones**: una vez por semana, una notificación dice qué se respaldó y qué no.

- **Botón en ajustes rápidos**, en **Velocidad y notificaciones**: *Hacer copia ahora* junto a Wi-Fi, al bajar la cortina de la pantalla. Empieza sin abrir la aplicación.

**Hacer copia de todo ahora**, debajo de tus carpetas, no espera a que le toque. **Enviado recientemente**, al pie de la página,
muestra lo último que se envió.

## Liberar espacio {#free-up-space}

**Liberar espacio** muestra lo que está en el teléfono y también en tu servidor, lo más grande primero. Elige lo que puede irse y toca la papelera: sale
del teléfono al instante y para siempre, para que quede espacio libre, y se queda en tu servidor.
La lista se basa en lo que la aplicación anotó al enviar cada archivo, así que aparece sin esperar. Al eliminar no se fía de esa nota: el servidor
lee su propia copia y la compara con la del teléfono byte a byte, justo antes de borrar cada archivo. Lo que no es igual se queda en el teléfono, y
si no se puede conectar con el servidor, no se borra nada.

Las fotos que llegaron al servidor de otro modo, por ejemplo copiadas desde un ordenador, aún no están en la lista. **Buscarlos**, debajo, las encuentra.

::: warning
Después de eso, tu servidor tendrá la única copia. Haz antes una [copia de seguridad del servidor](/run/backups).
:::

## Después de restaurar el servidor desde una copia de seguridad {#after-the-server-was-put-back-from-a-backup}

La aplicación detecta si la copia del servidor es anterior al último envío del teléfono o si se ha configurado un servidor nuevo en la misma dirección.
Vuelve a enviar automáticamente lo que falta, también a los álbumes. Las fotos que borraste del servidor no vuelven a subirse.
Si haces copia de una carpeta entera, la aplicación vuelve a enviar todo lo que falte en el servidor, incluso lo que borraste.

Los archivos que guardes con **Guardar sin conexión** siguen en el teléfono aunque ya no estén en el servidor. En **En este teléfono** puedes ver cuáles son.
La aplicación te pregunta antes de borrarlos y puedes volver a subirlos al servidor con **Subir a…**. Si ya no vas a recuperar el servidor, guarda esos archivos
desde **En este teléfono** antes de cerrar sesión. Al cerrarla se borran las copias del teléfono. La aplicación te pide confirmación antes de hacerlo.

## Si no se ejecuta {#if-it-does-not-run}

- **¿Está esperando?** La página Copia de seguridad y **Tareas** (en Ajustes) dicen a qué, y cuántos archivos: Wi-Fi, el cargador, la batería,
  que el teléfono se enfríe, o algo que tienes que arreglar, como un servidor con el disco lleno.
- **¿La detiene el teléfono?** Busca los ajustes de batería de KeptBox en los ajustes del teléfono y permítele ejecutarse en
  segundo plano sin restricciones.
- En *Ajustes → Registros* puedes ver qué hizo y cuándo.
