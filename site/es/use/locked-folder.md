# La carpeta bloqueada

La carpeta bloqueada es para fotos y vídeos que no quieres que nadie encuentre mientras mira otra cosa en tu teléfono. Lo que
hay en ella no se muestra en ningún otro sitio de KeptBox: ni en Fotos, ni en la búsqueda, ni en los álbumes.

Es una cerradura, no un cifrado. Quien administra el servidor puede leer estos archivos, igual que puede leer los demás tuyos. Para lo
que nadie más debe leer jamás está [la caja fuerte](/use/vault).

## Poner algo dentro {#put-something-in}

- **Dentro de la propia carpeta bloqueada:** pulsa **+** arriba y elige. En el teléfono vienen de su propia galería, de KeptBox o de
  un álbum de cualquiera de las dos; en el navegador, de KeptBox.
- **En el teléfono:** selecciona fotos o vídeos, abre **⋮** y elige **Mover a la carpeta bloqueada**. También está en el menú de
  una sola foto o archivo.
- **En el navegador:** selecciónalos en **Fotos** o en **Mis archivos** y elige lo mismo.

Primero se te pregunta, porque pasa más que un simple movimiento:

- Salen de sus álbumes y los enlaces a ellos dejan de funcionar. Ninguna de las dos cosas vuelve cuando los sacas de nuevo.
- Tus otros dispositivos sincronizados eliminan sus copias.
- En el teléfono, las copias de su galería se eliminan para siempre. Android te pide que lo permitas. KeptBox primero se asegura
  de que el servidor tiene exactamente el mismo archivo; si no puede, la copia se queda y se te avisa.
- Las fotos y los vídeos que solo están en este teléfono no se suben. KeptBox los mueve a su propio almacenamiento en el
  teléfono, que ni la galería ni ninguna otra aplicación pueden ver. Esto no necesita conexión, y no hace falta esperar: salen de
  la pantalla al instante. Hasta que Android te lo pregunte, siguen en la galería del teléfono.

Si tienes otra copia de la misma foto en alguna otra carpeta, esa no queda bloqueada.

## Abrirla {#open-it}

- **En el teléfono:** el icono de carpeta con un candado en la parte superior de **Fotos**, o **Carpeta bloqueada** en los ajustes,
  dentro de Seguridad. La primera vez pide la contraseña de tu cuenta, y después la abre tu huella o el PIN del teléfono. Un
  teléfono sin bloqueo de pantalla no puede abrirla.
- **En el navegador:** **Carpeta bloqueada** en el menú, debajo de **Fotos**, con la contraseña de tu cuenta.

Se cierra cuando la dejas, un minuto después de salir de la aplicación y después de unos diez minutos sin hacer nada. Las capturas
de pantalla están desactivadas mientras está abierta y lo que está en tu servidor no se guarda en el teléfono.

Un vídeo de ahí sigue cuando sales de la aplicación, en una ventana pequeña o solo con el sonido. Si no quieres eso, desactívalo
en el menú del propio vídeo; el ajuste de tus otros vídeos no cuenta aquí.

## Respaldar lo que solo está en tu teléfono {#back-up-what-is-only-on-your-phone}

La marca en la esquina de cada foto indica dónde está: una nube tachada significa solo en este teléfono, una nube significa en
KeptBox y una flecha significa de camino allí.

**Lo que solo está en este teléfono se pierde si eliminas KeptBox del teléfono, borras sus datos o pierdes el teléfono.** Para
tenerlo también en tu servidor, selecciónalo y elige **Respaldar**, o toca la nube en la parte superior de la carpeta para todo a la
vez. Va directamente a la carpeta bloqueada de tu servidor, donde nadie lo ve tampoco. La copia del teléfono se va cuando el
servidor tiene exactamente el mismo archivo y has salido de la carpeta.

Sin conexión, la carpeta bloqueada se abre igualmente con el bloqueo del propio teléfono y muestra lo que hay en ese
teléfono. Lo que está en tu servidor se añade solo cuando vuelve a estar disponible. Si cierras la sesión, las fotos del teléfono se
quedan ahí y vuelven a estar cuando inicies sesión con la misma cuenta.

## Antes de eliminar la app {#before-you-remove-the-app}

Abre **Ajustes** y elige **Antes de eliminar la app**, abajo del todo. Muestra lo que solo está en este teléfono y se eliminaría con la
app. Puedes respaldarlo en tu servidor o devolverlo a la galería del teléfono, sin necesidad de conexión. Cuando no queda nada, dice que
puedes eliminar la app. Instalar una versión nueva sobre la anterior no borra nada.

## Sacar o eliminar {#take-it-out-or-delete-it}

Selecciona lo que quieras y elige **Sacar de la carpeta bloqueada**: cada cosa vuelve a la carpeta en la que estaba, y lo que solo
está en este teléfono vuelve a la galería del teléfono.
**Lo que eliminas ahí desaparece.** No va a la papelera, donde se vería.

## Conviene saber {#good-to-know}

- Las copias de seguridad de tu servidor también tienen estos archivos, en una carpeta llamada «Locked folder». Lo que solo está en
tu teléfono no está en ellas.
- Los archivos en [discos conectados](/run/disks) y los archivos que otras personas compartieron contigo no se pueden bloquear.
- Si un ordenador guarda la carpeta en la que estaban, sus copias allí van a la papelera de ese ordenador (`.keptbox/trash` dentro de la carpeta). El
  programa pregunta si quieres eliminarlas. No se borran solas, y cada una solo si tu servidor sigue teniendo exactamente el mismo archivo.
- El resumen de almacenamiento dice cuánto espacio ocupa la carpeta bloqueada.
