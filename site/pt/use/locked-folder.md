# A pasta bloqueada

A pasta bloqueada é para fotos e vídeos que você não quer que ninguém encontre enquanto olha outra coisa no seu celular. O que está
nela não aparece em nenhum outro lugar do KeptBox: nem em Fotos, nem na busca, nem nos álbuns.

É uma tranca, não criptografia. Quem administra o servidor pode ler esses arquivos, assim como pode ler os seus outros. Para o que
ninguém mais pode jamais ler, existe [o cofre](/use/vault).

## Colocar algo dentro {#put-something-in}

- **Na própria pasta bloqueada:** pressione **+** no topo e escolha. No celular, eles vêm da própria galeria do celular, do KeptBox ou de um álbum de qualquer um dos dois; no navegador, do KeptBox.
- **No celular:** selecione fotos ou vídeos, abra **⋮** e escolha **Mover para a pasta bloqueada**. Também está no menu de uma
  única foto ou arquivo.
- **No navegador:** selecione-os em **Fotos** ou em **Meus arquivos** e escolha o mesmo.

Perguntamos antes, porque acontece mais do que uma movimentação:

- Eles saem dos álbuns e os links para eles param de funcionar. Nada disso volta quando você os tira de novo.
- Seus outros dispositivos sincronizados removem as cópias.
- No celular, as cópias na galeria dele são excluídas em definitivo. O Android pede que você permita isso. O KeptBox primeiro
  garante que o servidor tem exatamente o mesmo arquivo; se não conseguir, a cópia fica e você é avisado.
- Fotos e vídeos que estão só neste celular não são enviados. O KeptBox os move para o armazenamento próprio dele no celular, que
  nenhuma galeria e nenhum outro aplicativo conseguem ver. Isso não precisa de conexão, e você não precisa esperar: eles saem da
  tela na hora. Até o Android perguntar a você, eles ainda estão na galeria do celular.

Se você tiver outra cópia da mesma foto em alguma outra pasta, essa não é bloqueada.

## Abrir {#open-it}

- **No celular:** o ícone de pasta com um cadeado no topo de **Fotos**, ou **Pasta bloqueada** nas configurações em Segurança. Na
  primeira vez pede a senha da sua conta, e depois sua digital ou o PIN do celular abre. Um celular sem bloqueio de tela não
  consegue abrir.
- **No navegador:** **Pasta bloqueada** no menu, abaixo de **Fotos**, com a senha da sua conta.

Ela fecha quando você sai dela, um minuto depois de sair do aplicativo e após cerca de dez minutos em que você não faz nada. As
capturas de tela ficam desativadas enquanto ela está aberta, e o que está no seu servidor não é guardado no celular.

Um vídeo ali continua quando você sai do aplicativo, em uma janela pequena ou só com o som. Se você não quiser isso, desative
isso no menu do próprio vídeo; a configuração dos seus outros vídeos não vale aqui.

## Fazer backup do que está só no seu celular {#back-up-what-is-only-on-your-phone}

A marca no canto de cada foto diz onde ela está: uma nuvem riscada significa só neste celular, uma nuvem significa no KeptBox, e
uma seta significa a caminho de lá.

**O que está só neste celular se perde se você remover o KeptBox do telefone, limpar os dados dele ou perder o telefone.** Para
tê-lo também no seu servidor, selecione-o e escolha **Fazer backup**, ou toque na nuvem no topo da pasta para tudo de uma vez. Ele
vai direto para a pasta bloqueada do seu servidor, onde ninguém o vê também. A cópia no telefone vai embora quando o servidor tiver
exatamente o mesmo arquivo e você tiver saído da pasta.

Sem conexão, a pasta bloqueada ainda abre com o próprio bloqueio do telefone, e mostra o que está nesse telefone. O que está no seu servidor
aparece sozinho quando a conexão voltar. Se você sair, as fotos no telefone ficam lá e voltam a aparecer quando você entrar com a mesma conta.

## Antes de remover o aplicativo {#before-you-remove-the-app}

Abra **Configurações** e escolha **Antes de remover o aplicativo**, na parte de baixo. Ela mostra o que está só neste telefone e seria
excluído com o aplicativo. Você pode fazer backup no seu servidor ou colocar de volta na galeria do telefone, sem precisar de conexão.
Quando não sobrar nada, ela avisa que você pode remover o aplicativo. Uma nova versão instalada sobre a antiga não exclui nada.

## Tirar ou excluir {#take-it-out-or-delete-it}

Selecione o que quiser e escolha **Tirar da pasta bloqueada**: cada item volta para a pasta em que estava, e o que está só neste
celular volta para a galeria do celular.
**O que você exclui ali some.** Não vai para a lixeira, onde seria visto.

## Vale saber {#good-to-know}

- Os backups do seu servidor também têm esses arquivos, em uma pasta chamada “Locked folder”. O que está só no seu celular não está
  neles.
- Arquivos em [discos conectados](/run/disks) e arquivos que outras pessoas compartilharam com você não podem ser bloqueados.
- Se um computador mantém a pasta em que estavam, as cópias lá vão para a lixeira desse computador (`.keptbox/trash` na pasta). O
  programa pergunta se deve excluí-las. Elas não são excluídas sozinhas, e cada uma só sai se o seu servidor ainda tiver exatamente o mesmo arquivo.
- A visão geral do armazenamento diz quanto espaço a pasta bloqueada ocupa.
