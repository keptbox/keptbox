# Trazer arquivos

Em *Configurações → Arquivos → Trazer arquivos*, o KeptBox busca seus arquivos de onde eles estão agora. Tudo entra em uma nova pasta em Meus arquivos, e nada muda na origem. O processo continua em segundo plano, então você pode fechar a página.

<Shot name="bring-in" alt="Trazer arquivos: escolha onde eles estão" />

## Do Nextcloud, ownCloud ou de um NAS {#from-nextcloud-owncloud-or-a-nas}

Digite o endereço WebDAV, exatamente como aparece nas configurações do serviço, junto com seu nome de usuário e sua senha. Eles são usados apenas para essa importação e não ficam guardados.

## Do Google {#from-google}

1. Em [takeout.google.com](https://takeout.google.com), escolha o Drive e o Google Photos em arquivos `.zip`.
2. Quando o Google terminar de gerar os zips, baixe-os e envie-os para Meus arquivos.
3. Escolha um deles em *Trazer arquivos*. As fotos mantêm a data em que foram tiradas.

## Do Immich {#from-immich}

Informe o endereço em que você abre o Immich e uma chave de API: no Immich, em *Account settings → API keys → New API key*. A chave precisa ler ativos, álbuns e o usuário, e baixar ativos; ela é usada só para esta importação e não é guardada. Se o Immich roda no mesmo servidor que o KeptBox, use o endereço de rede dele (como `http://192.168.1.20:2283`), não `localhost`.

Fotos e vídeos vêm para uma pasta chamada *From Immich*, uma pasta para cada ano, com a data em que foram tirados. Álbuns viram álbuns com os mesmos nomes, e favoritos continuam favoritos. Itens arquivados também vêm; itens na lixeira e a pasta bloqueada não. Execute de novo mais tarde e só o que for novo será trazido: o que já está lá, com o mesmo nome e tamanho, não é trazido duas vezes.

As pessoas que você nomeou no Immich recebem os mesmos nomes em *Pessoas*, assim que o KeptBox encontrar seus rostos. As que estão ocultas no Immich não são incluídas.

## Do Dropbox {#from-dropbox}

Esta opção só aparece se quem administra o servidor tiver configurado uma [chave de aplicativo do Dropbox](/run/settings). Abra o Dropbox pela janela, autorize o KeptBox e cole o código exibido.

## De um disco {#from-a-disk}

Para muitos arquivos, o jeito mais rápido é copiá-los no próprio servidor, dentro de `files/<username>/` na pasta de dados. Eles aparecem sozinhos. Se preferir mantê-los no disco em que estão, [conecte o disco](/run/disks).
