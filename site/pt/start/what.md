# O que é o KeptBox

O KeptBox guarda seus arquivos e fotos em uma máquina sua: um PC antigo, um servidor pequeno ou um Raspberry Pi. Você abre
tudo no navegador ou no aplicativo Android, de casa ou de onde permitir.

<Shot name="files" alt="Uma pasta de documentos no aplicativo web" />

## O que você encontra {#what-you-get}

- **Arquivos**: pastas, envios de qualquer tamanho que continuam após uma interrupção, busca por nome e dentro de documentos, além de
  prévias de imagens, vídeos, músicas, PDFs e arquivos do Office no navegador. [Mais](/use/files)
- **Fotos**: todas por data, no mapa, em álbuns e pelas pessoas que aparecem nelas. [Mais](/use/photos)
- **Backup do celular**: a câmera e qualquer pasta que você escolher, em segundo plano. [Mais](/use/phone-backup)
- **Compartilhamento**: links com senha e data de validade, pastas e álbuns compartilhados com outras contas. [Mais](/use/sharing)
- **Como voltar atrás**: lixeira, versões antigas e o Rewind, que mostra seus arquivos como estavam em um dia anterior.
  [Mais](/use/undo)

## Como funciona {#how-it-works}

O servidor é um único programa, o `kept`. O aplicativo web e o banco de dados ficam dentro dele, então não há mais nada para rodar. Seus
arquivos são arquivos comuns em `files/<username>/`, dentro da pasta de dados. Arquivos que você copiar para lá por outros meios aparecem
em poucos segundos.

## Do que você precisa {#what-you-need}

- Uma máquina que fique ligada, com Linux em processador PC de 64 bits ou ARM. Um Raspberry Pi 4 ou 1 GB de memória já bastam.
- Um disco com espaço para seus arquivos e um segundo disco para uma cópia deles.
- Cerca de dez minutos.

## Posso confiar nele com meus arquivos? {#can-i-trust-it-with-my-files}

Ele é usado todos os dias em um servidor doméstico real e em celulares reais, e mais de 1.600 testes automatizados passam antes de cada alteração. Seus arquivos continuam sendo arquivos comuns no seu disco, então nada fica preso a um formato fechado. Mantenha um [backup](/run/backups), como com qualquer disco: o KeptBox faz um todas as noites se você indicar um local.
Como ele protege seus arquivos e como você mesmo pode verificar isso: [Privacidade e segurança](/about/security). Algo não está certo? [Fale conosco](/about/help).

A seguir: [instalar com Docker](/start/docker) ou [sem Docker](/start/linux).
