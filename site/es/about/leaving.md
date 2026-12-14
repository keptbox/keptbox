# Cómo irte

Deberías poder dejar de usar KeptBox cualquier día sin perder nada. No hay nada que cancelar.

## Tus archivos ya están ahí {#your-files-are-already-there}

Son archivos normales en carpetas normales, con sus propios nombres, dentro de `files/<username>/` en la carpeta de datos. Detén KeptBox y copia esa carpeta donde quieras. No hace falta ningún programa para leerla.

## Sin acceso al servidor {#without-access-to-the-server}

*Ajustes → Archivos → Exportar todos mis archivos* te da todo en un solo zip.

## Qué queda fuera {#what-does-not-come-along}

- **La caja fuerte.** Sus archivos están cifrados en el disco, así que sácalos primero: selecciónalos en la caja fuerte y descárgalos o elige **Mover a Mis archivos**.
- **Los álbumes, los nombres de personas, lo compartido y los enlaces** están en la base de datos, no en los archivos. Las fotos de un álbum siguen en sus carpetas.
- **Las versiones antiguas y la papelera** están en `.kept/` dentro de la carpeta de datos, con nombres que solo KeptBox conoce. Restaura lo que aún necesites.

## Cómo quitarlo {#removing-it}

Con Docker, ejecuta `docker compose down` donde está `compose.yml`. Con systemd, ejecuta `sudo systemctl disable --now keptbox`. Ninguno toca la carpeta de datos. Bórrala tú cuando te asegures de que ya tienes tus archivos.
