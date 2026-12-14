---
description: Instale o KeptBox no CasaOS, ZimaOS, Portainer, Dockge e outros sistemas de servidor doméstico com um único arquivo compose.
---

# Em um servidor doméstico

CasaOS, ZimaOS e sistemas parecidos deixam seu servidor com uma página de aplicativos. Como eles rodam aplicativos Docker, também rodam o KeptBox.

## CasaOS e ZimaOS {#casaos-and-zimaos}

1. Abra a **App Store**, entre em **Custom Install** e clique no botão de importar.
2. Cole este arquivo em **Docker Compose** e confirme:

<<< ../../../deploy/casaos/docker-compose.yml

3. Instale e abra o KeptBox pela página inicial.

Seus arquivos ficam em `/DATA/AppData/keptbox/data/files/<username>/`. Para guardá-los em outro disco, antes de instalar, mude a parte antes do `:` no volume. Por exemplo, troque `/DATA/AppData/keptbox/data` por `/mnt/hdd/keptbox`.

::: tip Na própria loja
O KeptBox ainda não está nas lojas de aplicativos deles. Ele vai estar disponível nelas depois do primeiro lançamento.
:::

## Portainer, Dockge e outros {#portainer-dockge-and-others}

Qualquer sistema que aceite um arquivo Docker Compose consegue rodar o KeptBox. Crie uma nova stack e cole esta:

<<< ../../../deploy/compose.yml

A pasta `./data` fica ao lado do arquivo da stack. Se quiser seus arquivos em outro lugar, coloque um caminho completo no lugar dela.

Próximo: [Primeiros passos](/start/first-steps).
