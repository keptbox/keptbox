<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="Logo do KeptBox">

# KeptBox

### Seus arquivos, em casa.

Sua própria nuvem privada para arquivos, fotos e backup do celular.<br>
Um pequeno programa em um computador seu. Gratuito e de código aberto.

[![Última versão](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![Licença: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](../../LICENSE)
![Servidor: Go](https://img.shields.io/badge/server-Go-00add8)
![Apps: Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![Apoiar](https://img.shields.io/badge/sponsor-♥-db61a2)](#apoie-o-keptbox)

[English](../../README.md) · [Türkçe](README.tr.md) · [Español](README.es.md) ·
[Deutsch](README.de.md) · [Français](README.fr.md) ·
**Português** · [中文](README.zh.md) ·
[日本語](README.ja.md) · [Русский](README.ru.md) ·
[العربية](README.ar.md)

*Esta é uma tradução; o README em inglês é a referência.*

**[Documentação](https://keptbox.github.io/keptbox/pt/)** ·
[Comece agora](#comece-em-um-minuto) ·
[Recursos](#o-que-ele-oferece) ·
[Apps](#apps) ·
[Segurança](#segurança-que-você-pode-conferir) ·
[Roadmap](#o-que-vem-por-aí) ·
[Apoiar](#apoie-o-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/hero.jpg" width="100%" alt="Arquivos e pastas no app web">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>de memória em repouso</td>
    <td align="center"><b>1 programa</b><br>sem banco de dados para configurar</td>
    <td align="center"><b>10 idiomas</b><br>e o seu é bem-vindo</td>
    <td align="center"><b>2.000+ testes</b><br>antes de cada alteração</td>
    <td align="center"><b>0</b><br>anúncios, rastreadores, planos pagos</td>
  </tr>
</table>

## Por que o KeptBox

- 📱 **Seu celular faz backup sozinho.** Câmera, WhatsApp e qualquer pasta que você escolher, em segundo plano, direto para o seu próprio disco.
- 🗂️ **Seus arquivos continuam sendo arquivos comuns.** Pastas normais no seu disco, acessíveis por qualquer programa. Se parar de usar o KeptBox, tudo continua lá.
- 🪶 **Leve o bastante para um computador antigo.** Cerca de 60 MB de memória em repouso. Um Raspberry Pi 4 ou um servidor com 1 GB dá e sobra.
- ⏪ **Apagou sem querer? Volte no tempo.** Lixeira, versões anteriores e o Rewind, que restaura uma pasta inteira exatamente como ela estava em uma data anterior.
- 🔒 **Privado de verdade.** Passkeys, login em duas etapas e um cofre criptografado que nem o seu próprio servidor consegue ler.
- 👨‍👩‍👧 **Feito para a família toda.** Uma conta e um limite de armazenamento para cada pessoa, pastas e álbuns compartilhados e links com senha e data de validade.
- 🚚 **A migração é fácil.** Traga tudo do Nextcloud, ownCloud, Immich, Dropbox, Google Takeout ou de um NAS.

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/photos.jpg" alt="A página Fotos do app web do KeptBox: uma linha do tempo das fotos de uma família organizadas por data"></td>
    <td width="33%"><img src="../../docs/assets/map.jpg" alt="Fotos em um mapa"></td>
    <td width="33%"><img src="../../docs/assets/my-files-dark.jpg" alt="Meus arquivos"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/share.jpg" alt="Um link de compartilhamento com senha e data de validade"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: seus arquivos como eles estavam"></td>
    <td><img src="../../docs/assets/vault.jpg" alt="O cofre, que o servidor não consegue ler"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Tela inicial do app Android: espaço livre, fotos e arquivos recentes">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Meus arquivos no celular">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="Página de Backup do app">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="Fotos no app Android">
</p>

<p align="center"><sub>Biblioteca de uma família fictícia. As fotos são do Unsplash (veja <a href="#agradecimentos">Agradecimentos</a>).</sub></p>

## Comece em um minuto

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Abra `http://<seu servidor>:8080` e crie sua conta. É só isso: seus arquivos ficam em `./data/files/<usuario>/`.

Não usa Docker, ou quer acessar de fora de casa? **[A documentação](https://keptbox.github.io/keptbox/pt/)** mostra cada opção passo a passo.

## O que ele oferece

| | |
|---|---|
| **Arquivos** | Envios de qualquer tamanho com retomada automática, busca por nome e dentro de documentos, favoritos. PDF, Word, Excel, PowerPoint, vídeos, músicas e arquivos compactados abrem direto no navegador. |
| **Fotos** | Por data, em um mapa, em álbuns e pelas pessoas que aparecem nelas. A pesquisa encontra palavras escritas em uma foto. Rostos e palavras são lidos no seu próprio servidor, se você ativar (isso exige mais memória). |
| **Celular** | Backup automático, arquivos salvos para uso offline, uma pasta bloqueada, o cofre, música e compartilhamento no app Android. |
| **Compartilhamento** | Links com senha e data de validade, pastas e álbuns compartilhados com outras pessoas e links para que outros enviem arquivos. |
| **Operação** | Vários discos, backup criptografado para um segundo disco, atualizações assinadas, WebDAV para o seu gerenciador de arquivos e rclone. SQLite embutido, ou PostgreSQL se preferir. |

## Apps

| | |
|---|---|
| **Web** | Tudo, em qualquer navegador. Já vem com o servidor. |
| **Android** | O APK está na página de [Releases](https://github.com/keptbox/keptbox/releases/latest), e o Obtainium mantém o app atualizado. F-Droid e Google Play estão a caminho. |
| **Linux** | Mantém as pastas iguais no seu computador, ou só faz backup delas, com arquivos sob demanda: AppImage, .deb, .rpm e Arch, na página de [Releases](https://github.com/keptbox/keptbox/releases/latest). [Como instalar](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | O programa de sincronização e backup para Windows 10 ou mais recente, com ícones de status nos seus arquivos: [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | O programa de sincronização e backup para macOS 13 ou mais recente, Apple e Intel: [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iOS** | Em andamento. Até lá: o app web. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Baixe no GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Baixe no Obtainium" height="40"></a>
</p>

## Segurança que você pode conferir

- **Mais de 2.000 testes automatizados** para o servidor, o app web e o app Android são executados antes de qualquer alteração entrar.
- **Os testes também são testados.** O código que protege arquivos, contas e compartilhamentos é quebrado de propósito para garantir que algum teste detecte a falha.
- **Nós mesmos atacamos o sistema.** Login, links de compartilhamento, envios e o cofre têm testes que tentam invadir o sistema, e as
  [revisões escritas](../../docs/reviews/) mostram o que foi encontrado e corrigido.
- **As atualizações são assinadas,** fazem uma cópia do banco de dados antes e nunca mexem em um banco de uma versão mais nova.
- **Nada fica escondido.** O [modelo de ameaças](../../docs/threat-model.md), as [lições aprendidas com vazamentos de terceiros](../../docs/security-lessons.md)
  e o [motivo de cada decisão](../../docs/adr/) estão neste repositório.

Ainda não foi feita uma auditoria externa; ela está no [roadmap](#o-que-vem-por-aí). Mantenha um backup, como em qualquer armazenamento: o KeptBox faz um toda noite se você
indicar um destino. Encontrou uma falha? Veja [SECURITY.md](../../SECURITY.md).

## Ajude o KeptBox a falar o seu idioma

O KeptBox fala inglês, turco, árabe, chinês, francês, alemão, japonês, português, russo e espanhol. Oito deles foram
traduzidos por máquina, então quem fala o idioma nativamente percebe na hora o que pode soar melhor. **Você não precisa saber programar:**
[veja como ajustar uma frase ou adicionar o seu idioma](https://keptbox.github.io/keptbox/pt/about/translating).

Algo não está funcionando ou está faltando? [Relate um problema](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) ou
[sugira uma ideia](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Todo relato é lido.

## O que vem por aí

Arquivos sob demanda no Windows · app para iOS · F-Droid e Google Play · uma auditoria externa de segurança ·
notas salvas como arquivos comuns. Em ordem, e como dar sua opinião: [o roadmap](https://keptbox.github.io/keptbox/pt/about/roadmap).

## Quem faz o KeptBox

Um engenheiro de software sênior decide o que o KeptBox é e como deve funcionar na prática, e usa o sistema todos os dias em um servidor doméstico real e em celulares reais. Toda alteração passa pelos mesmos testes e revisões — e tudo está aqui para ler e executar.

Quer compilar por conta própria? Com Go 1.27+, Node.js 24+ e pnpm, `make build` gera `./bin/kept`. Para contribuir com mudanças: [CONTRIBUTING.md](../../CONTRIBUTING.md).

## Apoie o KeptBox

O KeptBox é gratuito e vai continuar assim: sem planos pagos, sem anúncios, sem investidores. Se ele for útil para você, ajude o projeto a continuar:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Pague um café" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Criptomoedas" height="36"></a>
</p>

Confie apenas nas formas de contribuição listadas em [docs/funding.md](../../docs/funding.md) neste repositório.

## Licença

- Código: [GNU AGPL v3](../../LICENSE). Use, modifique e hospede livremente. Se você distribuir o software ou
  oferecê-lo como serviço em rede, publique suas alterações sob a mesma licença.
- O nome e o logo KeptBox são marcas registradas e não são cobertos pela licença do código:
  [TRADEMARK.md](../../TRADEMARK.md).
- Contribuições são aceitas sob o [Acordo de Licença de Contribuidor (CLA)](../../CLA.md).

## Agradecimentos

As fotos das capturas de tela e do vídeo promocional são de fotógrafos do
[Unsplash](https://unsplash.com), servidas pelo [Lorem Picsum](https://picsum.photos). A autoria de cada uma
é listada por [promo/dataset/photos.py](../../promo/dataset/photos.py) no arquivo `credits.txt` que ele gera.
Como o vídeo é feito: [promo/README.md](../../promo/README.md).
Obrigado, e obrigado aos projetos de código aberto sobre os quais o KeptBox é construído: Go, SQLite, PostgreSQL,
Svelte, Flutter e as bibliotecas listadas em `go.mod`, `package.json` e `pubspec.yaml`.
