# Copia de seguridad del teléfono

La aplicación de Android envía tus fotos, vídeos y cualquier carpeta que elijas a tu servidor, incluso cuando está cerrada.

<Shot phone name="phone-backup" alt="La página Copia de seguridad de la aplicación" />

## Activarla {#turn-it-on}

1. En la aplicación, abre *Ajustes → Copia de seguridad*, toca **Fotos y vídeos** y activa **Hacer copia de fotos nuevas**.
2. En **Álbumes de fotos**, elige qué álbumes del teléfono quieres enviar. También pueden convertirse en álbumes en KeptBox.
3. Permite que la aplicación pueda **ejecutarse en segundo plano** cuando te lo pida. Muchos teléfonos detienen las aplicaciones para ahorrar batería, y entonces
   las copias solo se hacen mientras la tienes abierta.

Las fotos se envían poco después de hacerlas y esperan a tener Wi-Fi. Con **También con datos móviles** se envían también sin Wi-Fi, y entonces los vídeos
tienen su propio interruptor.

## Otras carpetas {#other-folders}

**Añadir una carpeta**, en la página Copia de seguridad, sirve para elegir cualquier carpeta del teléfono, como la de las imágenes de WhatsApp. Cada carpeta tiene su
propia tarjeta y, detrás, sus propias opciones: adónde va (**Mis archivos** o la [caja fuerte](/use/vault)), cuándo, si también con datos móviles
y cuántas copias anteriores se conservan.

## Para todas ellas {#for-all-of-them}

Estas opciones están en la página Copia de seguridad, debajo de las carpetas, y cuentan para fotos y carpetas juntas:

- **Límite mensual de datos móviles**: cuánto pueden enviar las copias por datos móviles. Si un archivo superara ese límite, no empieza a enviarse y
  espera a tener Wi-Fi. Elige una cantidad o escribe la tuya, en MB o GB.
- **Solo mientras carga**: todo espera al cargador.

**Hacer copia de todo ahora**, debajo de tus carpetas, no espera a que le toque. **Enviado recientemente**, al pie de la página,
muestra lo último que se envió.

## Liberar espacio {#free-up-space}

**Liberar espacio** muestra lo que está en el teléfono y también en tu servidor, y lo elimina del teléfono si tú lo decides.
No se fía de los nombres: el servidor lee su propia copia y la compara con la del teléfono byte a byte, primero para hacer la lista
y de nuevo justo antes de borrar. Si no se puede conectar con el servidor, no se borra nada.

::: warning
Después de eso, tu servidor tendrá la única copia. Haz antes una [copia de seguridad del servidor](/run/backups).
:::

## Si no se ejecuta {#if-it-does-not-run}

- **¿Está esperando?** La página Copia de seguridad te dice a qué: Wi-Fi, el cargador o que el teléfono se enfríe.
- **¿La detiene el teléfono?** Busca los ajustes de batería de KeptBox en los ajustes del teléfono y permítele ejecutarse en
  segundo plano sin restricciones.
- En *Ajustes → Registros* puedes ver qué hizo y cuándo.
