# Todos os comandos

O KeptBox é um único programa, `kept`. Você raramente precisa de mais do que o `serve`, que inicia o servidor. O restante serve para cuidar dele.

::: tip Onde executá-los
Com o **Docker**, execute-os na pasta onde está o `compose.yml`. Com o **systemd**, execute-os como o usuário `kept` e informe a pasta de dados com `--data-dir`. Todo comando
mostra suas opções com `-h`, como em `kept move -h`.
:::

| Comando | O que faz | O servidor |
|---|---|---|
| [`kept serve`](#start-the-server) | Inicia o servidor | |
| [`kept backup`](#copy-the-database) | Copia o banco de dados | Pode estar rodando |
| [`kept restore`](#bring-back-an-encrypted-backup) | Restaura arquivos de um backup criptografado | Não é necessário |
| [`kept move`](#move-the-data-to-another-disk) | Move os dados para outro disco | Parado |
| [`kept database copy`](#change-the-database) | Copia entre SQLite e PostgreSQL | Parado |
| [`kept update`](#update-and-go-back) | Instala uma nova versão ou volta atrás | Pode estar rodando, ou parado para voltar |
| [`kept reset-2fa`](#help-someone-who-cannot-sign-in) | Desativa o login em duas etapas de uma pessoa | Pode estar rodando |
| [`kept version`](#which-version) | Mostra qual versão é esta | Pode estar rodando |

## Iniciar o servidor {#start-the-server}

O serviço ou o contêiner faz isso por você. Manualmente, para testar algo:

```sh
kept serve --data-dir ./data --listen 127.0.0.1:8080
```

Todas as opções dele também existem como [configurações](/run/settings).

## Copiar o banco de dados {#copy-the-database}

É seguro rodar enquanto o servidor funciona. Ele mostra onde a cópia foi salva.

::: code-group

```sh [Docker]
docker compose exec kept kept backup
```

```sh [systemd]
sudo -u kept kept backup --data-dir /srv/kept
```

:::

Isso copia apenas o banco de dados, sem os seus arquivos: veja [Backups](/run/backups).

## Restaurar um backup criptografado {#bring-back-an-encrypted-backup}

Precisa apenas do backup e da frase secreta dele, mesmo em uma máquina que nunca teve o KeptBox. A pasta de destino precisa estar vazia.

```sh
kept restore --target /mnt/usb/backup --to ./restored
kept restore --target rclone:mycloud:KeptBox --to ./restored
```

## Mover os dados para outro disco {#move-the-data-to-another-disk}

Ele verifica o espaço disponível, copia, compara cada byte e só então faz a troca. A cópia antiga permanece até você excluí-la.

::: code-group

```sh [Docker]
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

```sh [systemd]
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

:::

Quando tudo estiver funcionando, exclua a cópia antiga:

::: code-group

```sh [Docker]
docker compose run --rm kept move --remove-old
```

```sh [systemd]
sudo -u kept kept move --data-dir /srv/kept --remove-old
```

:::

Se o disco voltou montado em outro caminho, informe onde os dados estão agora usando `--found /new/path/keptbox` no lugar da pasta. Veja mais em [Qual disco](/start/disk).

## Trocar o banco de dados {#change-the-database}

O jeito fácil é em *Administração → Servidor → Banco de dados* no aplicativo web. Manualmente, com o servidor parado:

```sh
sudo -u kept kept database copy --data-dir /srv/kept --to postgres://kept:password@localhost/kept
```

O banco de dados de origem não é alterado. Em [PostgreSQL](/run/database) há todos os detalhes, inclusive o caminho de volta.

## Atualizar e voltar atrás {#update-and-go-back}

Com o Docker, o que se atualiza é a imagem:

```sh
docker compose pull && docker compose up -d
```

Sem o Docker:

```sh
sudo kept update --check    # apenas verifica se há uma versão mais nova
sudo kept update
sudo systemctl restart keptbox
```

Para voltar à versão anterior, veja [Atualizações e como voltar atrás](/run/updates).

## Ajudar quem não consegue entrar {#help-someone-who-cannot-sign-in}

Para alguém que perdeu o celular e os códigos de recuperação:

::: code-group

```sh [Docker]
docker compose exec kept kept reset-2fa alice
```

```sh [systemd]
sudo -u kept kept reset-2fa --data-dir /srv/kept alice
```

:::

## Qual versão {#which-version}

::: code-group

```sh [Docker]
docker compose exec kept kept version
```

```sh [systemd]
kept version
```

:::

## Ver o log {#look-at-the-log}

::: code-group

```sh [Docker]
docker compose logs -f
```

```sh [systemd]
journalctl -u keptbox -f
```

:::
