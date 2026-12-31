# Mudar para outra máquina

Tudo o que o KeptBox sabe está na sua pasta de dados: arquivos, contas, compartilhamentos, versões e configurações. Leve essa pasta junto, e a nova máquina vira a
antiga de novo.

::: tip Só outro disco?
Na mesma máquina, o `kept move` faz isso por você e verifica cada byte: [Qual disco](/start/disk).
:::

## 1. Pare o servidor antigo {#_1-stop-the-old-server}

Nunca copie a pasta de um servidor em execução: o banco de dados pode ser copiado pela metade.

::: code-group

```sh [Docker]
docker compose down
```

```sh [systemd]
sudo systemctl disable --now keptbox
```

:::

## 2. Copie a pasta de dados {#_2-copy-the-data-folder}

Ela é `./data` no Docker e `/srv/kept` no serviço do systemd. Se dentro dela houver um arquivo chamado `location`, seus dados foram movidos para outro disco: esse
arquivo diz onde eles estão, e é essa pasta que você deve copiar.

Na máquina nova, usando os seus próprios nomes no endereço:

::: code-group

```sh [Docker]
mkdir keptbox && cd keptbox
rsync -aH --info=progress2 you@old-server:keptbox/data/ ./data/
rsync you@old-server:keptbox/compose.yml .
```

```sh [systemd]
sudo rsync -aH --info=progress2 you@old-server:/srv/kept/ /srv/kept/
sudo chown -R kept:kept /srv/kept
```

:::

Repare na `/` no final das duas pastas. Com o systemd, [instale o KeptBox](/start/linux) na máquina nova antes desse passo e pare o serviço novamente. A conta com que
você entra na máquina antiga precisa ter permissão para ler a pasta.

## 3. Inicie o novo servidor {#_3-start-the-new-one}

::: code-group

```sh [Docker]
docker compose up -d
```

```sh [systemd]
sudo systemctl enable --now keptbox
```

:::

Use a mesma versão do KeptBox ou uma mais nova. Entre como antes, com a mesma senha.

## 4. Aponte tudo para ele {#_4-point-everything-to-it}

- Se o endereço mudou, defina `KEPT_PUBLIC_URL` com o [novo endereço](/start/outside) e altere o endereço no aplicativo no topo de *Configurações*.
  Você também pode entrar novamente pelo novo endereço. Se usar a mesma conta, o celular mantém os arquivos e não envia tudo de novo.
- Chaves de acesso pertencem a um nome de host. Se ele mudou, entre com sua senha e adicione-as novamente.
- Os links que você compartilhou antes só continuam funcionando se o endereço continuar o mesmo.

Guarde a pasta antiga até abrir alguns arquivos e fotos na máquina nova.

::: warning Um de cada vez
Não continue usando os dois. Eles não sabem nada um do outro, e o que você adicionar em um vai faltar no outro.
:::
