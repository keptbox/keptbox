# Compartilhamento

Clique com o botão direito em um arquivo ou pasta e escolha **Compartilhar link…**. A janela traz as duas opções: links para qualquer pessoa e pessoas com conta no seu servidor.

<Shot name="share" alt="Compartilhando uma pasta: um link ou uma pessoa deste servidor" />

## Com um link {#with-a-link}

Qualquer pessoa com o link pode abri-lo, sem precisar de conta. Você pode definir limites:

- **Ver e baixar**, ou **Somente envio**: uma caixa de entrega onde as pessoas podem adicionar arquivos sem ver nada.
- uma **data de validade**,
- uma **senha**, enviada por um canal diferente do link,
- um **limite de downloads** ou um limite para o total que pode ser enviado, já que os arquivos enviados ocupam espaço no seu armazenamento,
- os **tipos de arquivo** que as pessoas podem enviar: fotos e vídeos, músicas, documentos, somente PDF ou arquivos com as extensões que você digitar, como zip e stl.

Você pode alterar essas opções depois e o endereço continua o mesmo. Desative o link e ele para de funcionar na hora. **Links compartilhados**, no menu, mostra todos os seus, e quantas vezes cada um foi aberto. Suas próprias visitas não contam, e nada é guardado sobre quem veio.

Quando arquivos chegam por um link **Somente envio**, o KeptBox avisa você: no topo da página na web, na tela inicial do aplicativo e em uma notificação. **Abrir** leva você até a pasta.

As pessoas para quem você envia um link precisam conseguir acessar o seu servidor. Se ele estiver apenas na sua rede de casa ou no Tailscale, elas não conseguirão: veja [Acessar de fora](/start/outside).

### Arquivos de pessoas que você não conhece {#files-from-people-you-do-not-know}

O KeptBox guarda os arquivos enviados e nunca os executa. Se você pedir um PDF, ele também verifica o conteúdo do arquivo e
recusa arquivos compactados ou programas renomeados para terminar em .pdf. Mesmo assim, o KeptBox não é um antivírus.
Ao abrir um arquivo de alguém que você não conhece, tome o mesmo cuidado que teria ao abrir um anexo de e-mail.

## Com pessoas no seu servidor {#with-people-on-your-server}

Digite um nome e clique em **Compartilhar**. Em um arquivo, a pessoa pode ver e baixar. Em uma pasta, você também escolhe se ela pode **adicionar**, **editar** ou **excluir**. Tudo aparece para ela em **Compartilhados comigo**. O que ela excluir vai para a sua lixeira, não para a dela, para que você possa recuperar. Os arquivos que ela adicionar ocupam espaço no seu armazenamento, não no dela.

No aplicativo, o **+** coloca itens diretamente em uma pasta ou em um álbum que alguém compartilha com você, inclusive uma foto nova da câmera: escolha o destino no topo desse menu.

## Álbuns {#albums}

Para compartilhar fotos sem compartilhar uma pasta, compartilhe um [álbum](/use/photos#albums).

## Arquivos no cofre {#files-in-the-vault}

O link para um arquivo no [cofre](/use/vault) carrega a chave na parte do endereço depois do `#`, que os navegadores não enviam ao servidor. Quem tiver o link completo pode abrir o arquivo.
