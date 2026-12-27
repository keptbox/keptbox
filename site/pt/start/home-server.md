---
description: Instale o KeptBox no CasaOS, ZimaOS, umbrelOS, Portainer, Dockge e outros sistemas de servidor doméstico.
---

# Em um servidor doméstico

CasaOS, ZimaOS, umbrelOS e sistemas parecidos deixam seu servidor com uma página de aplicativos. Como eles rodam aplicativos Docker, também rodam o KeptBox.

## CasaOS e ZimaOS {#casaos-and-zimaos}

1. Abra a **App Store**, entre em **Custom Install** e clique no botão de importar.
2. Cole este arquivo em **Docker Compose** e confirme:

<<< ../../../deploy/casaos/docker-compose.yml

3. Instale e abra o KeptBox pela página inicial.

Seus arquivos ficam em `/DATA/AppData/keptbox/data/files/<username>/`. Para guardá-los em outro disco, antes de instalar, mude a parte antes do `:` no volume. Por exemplo, troque `/DATA/AppData/keptbox/data` por `/mnt/hdd/keptbox`.

## umbrelOS {#umbrelos}

1. Abra a **App Store**, depois o menu **⋯** e escolha **Community App Stores**.
2. Adicione o endereço `https://github.com/keptbox/umbrel-app-store`
3. Abra a loja do KeptBox, instale o KeptBox e crie a primeira conta.

Seus arquivos ficam na pasta de dados do aplicativo no Umbrel, em `data/keptbox/files/<username>/`.

## Portainer, Dockge e outros {#portainer-dockge-and-others}

Qualquer sistema que aceite um arquivo Docker Compose consegue rodar o KeptBox. Crie uma nova stack e cole esta:

<<< ../../../deploy/compose.yml

A pasta `./data` fica ao lado do arquivo da stack. Se quiser seus arquivos em outro lugar, coloque um caminho completo no lugar dela.

Próximo: [Primeiros passos](/start/first-steps).
