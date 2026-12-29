# Archivos

<Shot name="files" alt="Una carpeta en Mis archivos" />

## Añadir archivos {#adding-files}

Arrastra archivos o carpetas a la página, o pulsa **Subir**. Un archivo puede tener cualquier tamaño. Si se corta la conexión, añade el
mismo archivo otra vez y la subida seguirá donde se quedó.

Si ya hay un archivo con ese nombre, KeptBox te pregunta. **Reemplazar** guarda el anterior como versión; **Mantener ambos**
añade el nuevo con otro nombre.

Los archivos que copies por otros medios en `files/<username>/`, dentro de la carpeta de datos, también aparecerán.

## Trabajar con ellos {#working-with-them}

Haz clic derecho en un archivo o carpeta, o pulsa sus tres puntos, para ver todo lo que puedes hacer.

<Shot name="file-menu" alt="El menú de una carpeta" />

| Tecla | Qué hace |
|---|---|
| Flechas, Intro | Recorrer la lista, abrir |
| Espacio | Seleccionar |
| Ctrl A | Seleccionar todo |
| Esc | Quitar la selección |
| Ctrl C, Ctrl X, Ctrl V | Copiar, cortar y pegar en la siguiente carpeta que abras |
| Ctrl Z | Deshacer la última de estas acciones |
| Supr | Mover a la papelera |
| Mayús Supr | Eliminar para siempre, tras preguntar |
| Ctrl K | Buscar |

En un Mac, usa ⌘ en lugar de Ctrl.

Una copia, o un movimiento a otro disco, puede tardar un poco. Una barra muestra cuánto lleva y puedes detenerlo ahí: lo que aún no ha terminado se queda donde estaba. Sigue adelante aunque cierres la página o la aplicación.

## Verlos {#looking-at-them}

Las imágenes, los vídeos, la música, los archivos PDF, de texto y zip, así como los de Word, Excel y PowerPoint, se abren en el navegador. Se muestran,
pero no se editan: para cambiar un documento, descárgalo o ábrelo por [WebDAV](/use/webdav).

También se abren modelos 3D (`.glb`, `.gltf`, `.obj`, `.stl`): gíralos con el ratón o el dedo, acércalos y reproduce sus animaciones. Los dibuja tu navegador, así que no suponen
carga para el servidor. Guarda las imágenes de un modelo en la carpeta donde las busca. Un `.blend` muestra la imagen pequeña que Blender guardó en él.

Los archivos se ven como hojas de papel. El color depende del tipo de archivo. En *Ajustes → Apariencia* puedes elegir qué aparece en las hojas, letras (PDF, XLS) o símbolos, y qué aspecto tienen tus carpetas.

Una nota de Markdown (`.md`) se muestra con su formato, incluso una escrita en Obsidian: funcionan sus imágenes, tablas, recuadros de aviso y enlaces a otras notas.

## Encontrarlos {#finding-them}

<Shot name="search" alt="Resultados de búsqueda por nombre y dentro de los archivos" />

La búsqueda mira los nombres y también el interior de archivos de texto, de Word y OpenDocument, y de PDF que contengan texto. Una página escaneada o
una foto son una imagen: sus palabras se encuentran cuando el administrador activa [leer texto en fotos](/run/faces#text-in-photos). Los acentos no importan: `cicek` encuentra `çiçek`. El servidor nunca busca en los archivos de la
[caja fuerte](/use/vault), ya que no puede leerlos.

## En qué se va el espacio {#where-the-room-goes}

**Almacenamiento**, al pie del menú, muestra tus carpetas y archivos más grandes y te ayuda a hacer limpieza. Lo que eliminas sigue contando hasta que
sale de la papelera.
