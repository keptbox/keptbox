---
description: "Tudo o que o KeptBox faz em uma só lista: arquivos, fotos com reconhecimento de rostos, mapa e álbuns, backup do celular, programas para Windows, macOS e Linux, compartilhamento, música, cofre criptografado e backups do servidor."
---

# Tudo o que o KeptBox faz

O KeptBox é um pequeno servidor só seu para arquivos, fotos, backup do celular e músicas. Aqui está a lista completa, com links para saber mais sobre cada recurso. Tudo é
gratuito e já vem na versão que você pode baixar hoje.

| Onde | O que você encontra |
|---|---|
| Servidor | Linux em um PC de 64 bits ou em um aparelho com processador ARM, com ou sem Docker. Um Raspberry Pi 4 ou 1 GB de memória já basta |
| Navegador | O aplicativo web, em qualquer computador, celular ou tablet. Já vem com o servidor |
| Android | Um aplicativo para Android 7.0 ou mais recente |
| Windows, macOS, Linux | Um [programa](/use/computer) que mantém as pastas iguais no computador e no servidor ou só faz backup delas |
| iPhone, iPad | O aplicativo web no navegador. Um aplicativo próprio está [a caminho](/about/roadmap) |

## Fotos e vídeos {#photos-and-videos}

- Uma **linha do tempo** com todas as fotos e vídeos por dia, mês e ano, seja qual for a pasta em que estão. [Mais](/use/photos)
- As **pessoas** que aparecem nas fotos e nos vídeos. O KeptBox identifica os rostos no seu próprio servidor e você dá nome a cada um.
- O **mapa** dos lugares onde você tirou as fotos e gravou os vídeos.
- **Álbuns**, inclusive compartilhados, em que outras pessoas do seu servidor também podem adicionar fotos.
- **Neste dia** mostra fotos da mesma data em anos anteriores.
- **Pesquisar** encontra palavras escritas nas imagens, como em um recibo ou numa placa. No aplicativo, você também pode pesquisar por pessoa, álbum, data e nome do arquivo.
- **Limpeza** ajuda a encontrar fotos muito parecidas ou desfocadas, capturas de tela, arquivos idênticos, os maiores e os mais antigos.
- **Fotos em movimento**, **apresentação de slides**, opções para girar e recortar com a possibilidade de desfazer e detalhes da câmera.
- Os **vídeos** começam a tocar sem precisar baixar tudo antes e continuam de onde você parou. No aplicativo, você também pode assistir em uma janelinha ou ouvir com a tela apagada.
- Uma **[pasta bloqueada](/use/locked-folder)** protegida pela sua digital para o que ninguém deve ver por acaso.
- O aplicativo guarda a linha do tempo inteira no celular. Assim, ela aparece na hora, mesmo sem conexão.

## Backup do celular {#phone-backup}

- **Fotos e vídeos novos** vão automaticamente para o seu servidor, mesmo com o aplicativo fechado. [Mais](/use/phone-backup)
- **Qualquer outra pasta** também, como a do WhatsApp, a de gravações ou a de downloads. Você escolhe os horários e os arquivos de cada uma.
- Nada é enviado duas vezes. Se o envio for interrompido, ele continua de onde parou.
- **Somente Wi-Fi**, limite de dados móveis ou envio só enquanto o celular carrega. Você decide.
- **Pastas do seu jeito**, por álbum, ano, mês ou dia.
- **Liberar espaço** remove as fotos do celular depois que o servidor compara a cópia dele com a do celular, byte por byte.
- O backup pode ir para uma **pasta que alguém compartilhou com você** para reunir as fotos da família.

## Arquivos {#files}

- **Arquivos de qualquer tamanho**. Os envios continuam depois de uma interrupção. [Mais](/use/files)
- **Você pode abrir no navegador** arquivos PDF, Word, Excel e PowerPoint, imagens, vídeos, músicas, textos, notas em Markdown, arquivos zip e modelos 3D.
- **Pesquisar** por nome e dentro dos documentos.
- **Arquivos offline** no celular.
- **[Desfazer](/use/undo)** inclui a Lixeira, versões antigas e a opção Voltar no tempo, que restaura uma pasta inteira como estava em um dia anterior.
- **[WebDAV](/use/webdav)** para gerenciadores de arquivos, rclone e outros programas.

## No computador {#on-your-computer}

- Um programa para **[Windows, macOS e Linux](/use/computer)** que sincroniza as pastas nos dois sentidos ou só faz backup delas.
- Com uma só opção, você envia as pastas Área de Trabalho, Documentos e Imagens para o servidor.
- Ícones de status nos arquivos, o KeptBox ao lado dos seus discos e a opção **Enviar para o KeptBox** no gerenciador de arquivos.
- Você pode deixar de fora subpastas e tipos de arquivo, limitar a velocidade e pausar a sincronização quando o computador estiver na bateria.
- **Arquivos sob demanda** no Linux. Todos aparecem, mas cada um só é baixado quando você o abre.

## Música {#music}

- Suas músicas por álbum, artista e pasta, com as capas dos álbuns. [Mais](/use/music)
- Álbuns que você cria, fila de reprodução, temporizador para dormir, músicas disponíveis offline e controles na tela de bloqueio do celular.

## Compartilhamento {#sharing}

- **Links** para qualquer pessoa, com senha, data de validade e limite de downloads. [Mais](/use/sharing)
- **Links de envio** para quem não tem conta enviar arquivos só dos tipos que você permitir.
- **Pastas e álbuns para as pessoas do seu servidor** verem, adicionarem, editarem ou excluírem arquivos. Uma pasta compartilhada pode aparecer na página Fotos de cada pessoa.

## Privacidade e segurança {#private-and-safe}

- Um **[cofre criptografado](/use/vault)**. A criptografia é feita no seu aparelho antes do envio, então nem o seu servidor consegue ler o conteúdo. Você pode fazer backup de pastas do celular e do computador no cofre mesmo quando ele está trancado.
- **[Chaves de acesso e login em duas etapas](/use/signing-in)**, uma lista dos seus aparelhos e uma senha de aplicativo para cada programa.
- **Sem telemetria, sem anúncios e sem conta com a gente.** [O que sai do seu servidor](/about/security)

## Para quem administra o servidor {#for-whoever-runs-the-server}

- **Um único programa** com o aplicativo web e o banco de dados (SQLite) incluídos. Se preferir, use o [PostgreSQL](/run/database).
- **[Uma conta para cada pessoa](/run/people)**, com limite de espaço.
- **[Vários discos](/run/disks)**, inclusive os que já têm arquivos. Tudo aparece como está.
- **[Um SSD para o banco de dados](/start/disk)** e as miniaturas, se quiser, e um disco grande para os arquivos. Esse disco pode ficar em espera enquanto você navega pelo KeptBox.
- **[Um backup toda noite](/run/backups)** em outro disco ou, com criptografia, em um dos cerca de 70 serviços de nuvem disponíveis. Isso também funciona com Docker. A cada backup, o KeptBox lê alguns arquivos do local de backup para conferir se estão intactos.
- **[Atualizações assinadas](/run/updates)**, com a opção de voltar à versão anterior.
- **[Importação de arquivos](/use/bring-in)** do Nextcloud, ownCloud, Immich, Dropbox, Google Takeout ou de um NAS. Do Immich também vêm os álbuns, os favoritos e os nomes das pessoas.
- Os dez idiomas disponíveis são inglês, turco, árabe, chinês, francês, alemão, japonês, português, russo e espanhol.

## O que fica de fora {#what-it-leaves-out}

O KeptBox não tem calendário, contatos, e-mail nem bate-papo. Você pode ver documentos do Office, mas não pode editá-los. Os vídeos são reproduzidos como foram gravados, sem
conversão. No Android, o backup das fotos é automático. No iPhone, você envia as fotos pelo navegador.

## E se você parar de usar o KeptBox {#and-if-you-stop-using-it}

Cada arquivo é um arquivo comum em uma pasta comum no seu disco. [Como sair](/about/leaving)
