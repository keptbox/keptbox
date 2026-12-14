<div align="center">

<img src="../../web/static/favicon.svg" width="96" alt="Logotipo do KeptBox">

# KeptBox

### Seus arquivos, em casa.

Um lar rápido, privado e auto-hospedado para seus arquivos e fotos:<br>
um aplicativo web e um aplicativo Android, um pequeno servidor que é seu.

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
[Começar](#comece-em-um-minuto) ·
[Recursos](#o-que-ele-oferece) ·
[Apps](#apps) ·
[Segurança](#segurança-que-você-pode-conferir) ·
[Roadmap](#o-que-vem-a-seguir) ·
[Apoiar](#apoie-o-keptbox)

</div>

<p align="center">
  <img src="../../docs/assets/files.jpg" width="100%" alt="Arquivos e pastas no aplicativo web">
</p>

<table>
  <tr>
    <td width="33%"><img src="../../docs/assets/document.jpg" alt="Um documento do Word aberto no navegador"></td>
    <td width="33%"><img src="../../docs/assets/search.jpg" alt="Busca por nome e dentro de documentos"></td>
    <td width="33%"><img src="../../docs/assets/share.jpg" alt="Um link de compartilhamento com senha e data de validade"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/vault.jpg" alt="O cofre, que o servidor não consegue ler"></td>
    <td><img src="../../docs/assets/rewind.jpg" alt="Rewind: seus arquivos como estavam"></td>
    <td><img src="../../docs/assets/photos.jpg" alt="A página Fotos do aplicativo web do KeptBox: uma linha do tempo com as fotos de uma família por data"></td>
  </tr>
  <tr>
    <td><img src="../../docs/assets/map.jpg" alt="Fotos em um mapa"></td>
    <td><img src="../../docs/assets/music.jpg" alt="Música tocando no navegador"></td>
    <td><img src="../../docs/assets/administration.jpg" alt="Pessoas, discos e backups"></td>
  </tr>
</table>

<p align="center">
  <img src="../../docs/assets/phone-home.jpg" width="23%" alt="Tela inicial do aplicativo Android: espaço livre, fotos e arquivos mais recentes">
  &nbsp;
  <img src="../../docs/assets/phone-files.jpg" width="23%" alt="Meus arquivos no celular">
  &nbsp;
  <img src="../../docs/assets/phone-backup.jpg" width="23%" alt="A página Backup do aplicativo">
  &nbsp;
  <img src="../../docs/assets/phone-photos.jpg" width="23%" alt="A seção Fotos do aplicativo Android">
</p>

<p align="center"><sub>Biblioteca de uma família fictícia. As fotos são do Unsplash (veja <a href="#agradecimentos">Agradecimentos</a>).</sub></p>

---

O KeptBox guarda seus arquivos e fotos na sua própria casa: seus
arquivos no seu próprio disco, o backup das fotos do seu celular, compartilhamento com a família e mais ninguém
no meio do caminho. Sem anúncios, sem telemetria, sem conta conosco.

Ele foi feito para aquela caixinha embaixo da TV: **um único programa, sem servidor de banco de dados, sem Redis, sem cron**. Um
Raspberry Pi 4 ou uma VPS de 1 GB já são suficientes.

## Por que o KeptBox

| | |
|---|---|
| 🗂️ **Seus arquivos continuam sendo arquivos comuns** | Cada arquivo é um arquivo normal no seu disco. Se você parar de usar o KeptBox, suas pastas continuam lá. Copie arquivos para lá com um gerenciador de arquivos, rsync ou SMB: eles aparecem em segundos. |
| ⚡ **Um único programa pequeno** | Um único binário em Go com o aplicativo web embutido. Nada mais para instalar, atualizar ou manter rodando. |
| 🛡️ **Atualizações que não podem danificar seus dados** | Cada nova versão faz uma cópia do banco de dados antes de alterá-lo, atualiza a partir de qualquer versão anterior e se recusa a mexer em um banco de dados de uma versão mais nova. Testado com pastas de dados deixadas por compilações antigas reais. |
| 🗑️ **Nada é apagado silenciosamente** | Tudo vai para a lixeira, versões antigas são mantidas e uma pasta pode voltar a ser como era em qualquer data. Um disco que não está montado nunca é interpretado como "tudo foi apagado". |
| 🔄 **Sincronização feita do jeito certo** | IDs de arquivo estáveis, revisões e um registro de alterações no servidor. Renomeações são acompanhadas, os dois lados de um conflito são preservados e envios interrompidos são retomados. |
| 🔒 **Privado desde a concepção** | Passkeys, login em duas etapas, um cofre criptografado que o servidor não consegue ler, links de compartilhamento com senha e data de expiração. |

## O que ele oferece

**Arquivos**: pastas, envios retomáveis de qualquer tamanho, lixeira, versões, retorno a uma data anterior, favoritos,
busca por nome e dentro de documentos, visualização de imagens, vídeo, áudio, PDF, texto, arquivos compactados e
documentos do Word, Excel e PowerPoint, direto no navegador.

**Fotos**: linha do tempo por data, mapa, álbuns compartilhados com outras pessoas e reconhecimento e
agrupamento das pessoas nas suas fotos, tudo no seu próprio servidor.

**Backup do celular**: câmera e qualquer pasta que você escolher (incluindo WhatsApp), em segundo plano, mantendo
os álbuns do celular como álbuns.

**Compartilhamento**: links com senha e data de validade, pastas compartilhadas com outras contas, álbuns.

**Para o administrador da família**: contas com limites de armazenamento, vários discos (compartilhados ou um por pessoa),
backup criptografado para um segundo disco, SQLite ou PostgreSQL (que o próprio KeptBox pode configurar e executar), WebDAV para qualquer gerenciador de arquivos e rclone,
importação do Google Takeout, Dropbox, Immich e outros servidores WebDAV.

**Idiomas**: inglês e turco, além de árabe, chinês, francês, alemão, japonês, português,
russo e espanhol (tradução automática). [Ajude a corrigir uma](https://keptbox.github.io/keptbox/pt/about/translating), ou acrescente a sua.

## Comece em um minuto

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Abra `http://<your server>:8080` e crie a conta de administrador. Seus arquivos ficam em
`./data/files/<username>/`.

De fora da sua casa, com HTTPS: Tailscale (a opção mais simples), Cloudflare Tunnel, Caddy ou nginx,
cada um com uma configuração testada. **[A documentação](https://keptbox.github.io/keptbox/pt/)** cobre tudo isso, cada
recurso, backups, atualizações e solução de problemas. [O guia de instalação](../../docs/install.md) também está aqui, em uma página só.

## Apps

| | |
|---|---|
| **Web** | Tudo, em qualquer navegador. Já vem com o servidor. |
| **Android** | Arquivos, fotos, backup, arquivos offline, o cofre, compartilhamento. O APK está na página de [Releases](https://github.com/keptbox/keptbox/releases/latest), e o Obtainium mantém tudo atualizado. Google Play e F-Droid estão chegando. |
| **Desktop** *(em breve)* | Pastas mantidas iguais no seu computador e no seu servidor, nos dois sentidos. Uma prévia para Linux está em testes agora, com o Dolphin mostrando em cada arquivo se ele está guardado; Windows e macOS vêm em seguida. Veja [o que vem a seguir](#o-que-vem-a-seguir). |
| **iOS** | Em andamento. |
| **Qualquer outra coisa** | WebDAV: Windows Explorer, macOS Finder, Dolphin, Nautilus, rclone. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Baixe no GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Baixe no Obtainium" height="40"></a>
</p>

O aplicativo e o servidor avisam quando sai uma nova versão e só confiam em lançamentos assinados com a
chave do KeptBox. Atualizar é um comando só, ou um único botão em Administração, onde o KeptBox pode substituir o próprio programa.

## Segurança que você pode conferir

Um servidor de arquivos guarda o que mais importa para as pessoas, por isso tudo o que sustenta as afirmações acima está
neste repositório, para você ler e executar:

- **Mais de 2.000 testes automatizados, executados antes de cada commit.** 889 testes em Go para o servidor (a suíte inteira
  roda uma segunda vez com PostgreSQL), 269 testes de navegador que clicam pelo aplicativo web real, 903 testes do
  aplicativo Android. Uma alteração só entra depois que todos eles passam.
- **Testes que também são testados.** O código que protege arquivos, contas e compartilhamentos é quebrado de propósito,
  uma regra de cada vez, para provar que um teste falha quando deveria: mais de cem verificações de mutação desse tipo até
  agora, cada uma registrada com o que ela quebrou.
- **Atacado, não apenas testado.** Login, links de compartilhamento, envios por links, o cofre e
  tudo o que lê arquivos vindos de desconhecidos têm testes que tentam quebrá-los, além de revisões documentadas:
  [compartilhamento](../../docs/reviews/2026-11-sharing-review.md), [o cofre](../../docs/reviews/2026-11-vault-review.md),
  [todo o código-fonte, antes da primeira versão](../../docs/reviews/2026-12-before-release.md).
- **Cada decisão documentada.** 62 [registros de decisão de arquitetura](../../docs/adr/) explicam o que foi
  escolhido e o que isso custa.
- **Erros também documentados.** [Lições de segurança](../../docs/security-lessons.md) e um
  [modelo de ameaças](../../docs/threat-model.md).
- **Relatando uma falha:** veja [SECURITY.md](../../SECURITY.md).

A versão 0.9 é a primeira pública, depois de uso diário em um servidor doméstico real. Uma auditoria externa ainda não foi feita e está
na lista abaixo. Mantenha um backup, como com qualquer armazenamento: o KeptBox faz um toda noite se você der um lugar para ele.

**Algo errado, ou faltando?** [Relate um problema](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) ou
[sugira uma ideia](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Todo relato é lido.

## O que vem a seguir

- **Aplicativo desktop**: a versão para Linux saindo da fase de testes, com arquivos sob demanda (tudo o que está no
  servidor visível no seu computador e baixado ao abrir); depois Windows e macOS
- **Aplicativo iOS**
- **KeptNotes**: notas guardadas como arquivos Markdown simples nas suas próprias pastas, para que busca,
  compartilhamento, backup e cofre funcionem também com elas
- Lançamento do aplicativo Android no **Google Play**
- **Uma auditoria de segurança externa**
- Edição de documentos do Office no navegador, como integração opcional

Em ordem, e como dar sua opinião: [o roadmap](https://keptbox.github.io/keptbox/pt/about/roadmap).

## Como é construído

O KeptBox é um trabalho em equipe entre um engenheiro de software e o Claude, uma IA. O engenheiro decide o que
o KeptBox é e como ele deve parecer, usa todos os dias em um servidor doméstico real e em celulares reais, testa cada
compilação e devolve o que não está bom o bastante. O Claude escreve a maior parte do código. Centenas de rodadas disso, não um único
prompt, trouxeram o projeto até aqui. O que o torna seguro é o crivo pelo qual toda alteração passa, seja quem for que a escreveu: a suíte completa de testes acima, as
verificações de mutação e uma justificativa escrita para cada decisão ([ADRs](../../docs/adr/)). Não acredite apenas na nossa
palavra: os testes, as revisões e os registros de decisão estão todos aqui para você ler e executar.

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

Compilar a partir do código-fonte requer Go 1.27+, Node.js 24+ e pnpm: `make build` gera `./bin/kept`,
e `tools/check.sh` executa todas as verificações. Veja [CONTRIBUTING.md](../../CONTRIBUTING.md).

## Apoie o KeptBox

O KeptBox é gratuito e de código aberto, e vai continuar assim: recursos de que as pessoas precisam nunca serão pagos,
e nenhum recurso gratuito vai para trás de um paywall. Sem anúncios, sem telemetria, sem investidores: ele é sustentado
pelas pessoas que o usam. Se ele é útil para você, você pode ajudar a mantê-lo vivo:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Pague um café" height="36"></a>
  <a href="../../docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Criptomoedas e onde o dinheiro é aplicado: [docs/funding.md](../../docs/funding.md). Confie apenas nos endereços que
aparecem nesse arquivo neste repositório.

## Licença

- Código: [GNU AGPL v3](../../LICENSE). Use, modifique e hospede livremente. Se você distribuir ou
  oferecer como um serviço em rede, publique suas alterações sob a mesma licença.
- O nome e o logotipo KeptBox são marcas registradas, não cobertas pela licença do código:
  [TRADEMARK.md](../../TRADEMARK.md).
- Contribuições são aceitas sob o [Acordo de Licença de Contribuidor](../../CLA.md).

<a id="thanks"></a>

## Agradecimentos

As fotos nas capturas de tela e no vídeo promocional são de fotógrafos no
[Unsplash](https://unsplash.com), servidas pelo [Lorem Picsum](https://picsum.photos). Quem tirou cada uma
está listado por [promo/dataset/photos.py](../../promo/dataset/photos.py) no arquivo `credits.txt` que ele gera.
Como o vídeo é feito: [promo/README.md](../../promo/README.md).
Obrigado a eles, e obrigado aos projetos de código aberto sobre os quais o KeptBox é construído: Go, SQLite, PostgreSQL,
Svelte, Flutter e as bibliotecas listadas em `go.mod`, `package.json` e `pubspec.yaml`.
