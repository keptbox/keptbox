# Instalando o KeptBox

O KeptBox é um único programa, sem outros serviços para rodar. Um Raspberry Pi 4 ou um VPS de 1 GB
já é suficiente. Seus arquivos ficam guardados como arquivos comuns na pasta de dados.

- [1. Como iniciar](#1-start-it): Docker ou o binário com systemd
- [2. Primeiros passos](#2-first-steps)
- [3. Acessando de fora](#3-reaching-it-from-outside): Tailscale, Cloudflare Tunnel, Caddy, nginx
- [4. Conectando gerenciadores de arquivos e rclone (WebDAV)](#4-connecting-file-managers-and-rclone-webdav)
- [5. Backups](#5-backups)
- [6. Atualização e reversão](#6-updating-and-rolling-back)
- [7. Configurações](#7-settings)
- [8. Solução de problemas](#8-troubleshooting)

## 1. Como iniciar {#_1-start-it}

### Com Docker (recomendado) {#with-docker-recommended}

<!-- #region docker -->

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d        # ou: podman compose up -d
```

Abra `http://<this machine>:8080`. Os arquivos ficam em `./data/files/<username>/`.

O servidor roda como o dono da pasta `./data`, nunca como root. Quando a pasta é nova (criada pelo
Docker como root), ela passa para o uid 1000 na primeira inicialização (`KEPT_UID` e `KEPT_GID`
permitem escolher outro). Se `./data` pertencer ao root e já tiver arquivos, o servidor recusa iniciar:
passe a pasta para o usuário certo com `sudo chown -R`.

Com Podman rootless (Fedora e similares), adicione duas coisas ao serviço `kept`: `:Z` no final do
volume (`- ./data:/data:Z`), senão o SELinux bloqueia o acesso do contêiner a `./data`; e
`userns_mode: keep-id`, para que o servidor rode como você e os arquivos em `./data` continuem sendo
seus, em vez de pertencerem a um número que só o Podman conhece. `podman-compose up -d` lê o mesmo arquivo.

O compose.yml também monta `/mnt` e `/media` da máquina, onde o Linux coloca outros discos: quando há
mais de um disco, a primeira página da configuração pergunta em qual deles guardar seus arquivos, e eles
vão para uma pasta `keptbox` lá dentro (`./data` guarda um pequeno arquivo que aponta para esse local).
O KeptBox precisa ter permissão de escrita lá: passe a pasta do disco para o usuário com que o KeptBox
roda (uid 1000, a menos que `KEPT_UID` indique outro). Com SELinux (Fedora), o contêiner só enxerga esses
discos com `security_opt: [label=disable]` no serviço `kept`; nunca coloque `:Z` em `/mnt`, pois isso
reclassificaria o disco inteiro. Remova essas duas linhas se quiser manter tudo em `./data`.

<!-- #endregion docker -->

### Sem Docker (systemd) {#without-docker-systemd}

<!-- #region systemd -->

Estes comandos baixam a [versão mais recente](https://github.com/keptbox/keptbox/releases/latest) para a sua máquina (um PC ou
Raspberry Pi com sistema 64 bits), verificam o arquivo e o salvam como `kept`:

```sh
VERSION=$(curl -fsSLo /dev/null -w '%{url_effective}' https://github.com/keptbox/keptbox/releases/latest | sed 's|.*/v||')
FILE=kept-$VERSION-linux-$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/$FILE"
curl -fLO "https://github.com/keptbox/keptbox/releases/download/v$VERSION/SHA256SUMS"
grep " $FILE\$" SHA256SUMS | sha256sum -c && mv "$FILE" kept && chmod +x kept
```

Depois, configure-o como um serviço, com um usuário próprio:

```sh
curl -fO https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/systemd/keptbox.service
sudo useradd --system --home /srv/kept --create-home kept
sudo install -m 755 kept /usr/local/bin/kept
sudo cp keptbox.service /etc/systemd/system/
sudo systemctl enable --now keptbox
```

> [!IMPORTANT]
> A unidade escuta em `127.0.0.1:8080`, para uso atrás do Tailscale ou de um proxy reverso. Para acessar o KeptBox de outras
> máquinas da sua rede, mude `KEPT_LISTEN` para `:8080`: rode `sudo systemctl edit keptbox`, adicione as duas linhas
> abaixo e reinicie o serviço.

```ini
[Service]
Environment=KEPT_LISTEN=:8080
```

O serviço roda isolado: ele só pode gravar em `/srv/kept`. Para usar outros discos, veja
[Discos e o serviço systemd](#disks-and-the-systemd-service).

<!-- #endregion systemd -->

### Qual disco usar {#which-disk}

<!-- #region which-disk -->

O KeptBox guarda tudo em uma única pasta: seus arquivos, as versões antigas e o banco de dados. Por padrão,
essa pasta é `./data`, no disco de onde o programa roda. Se esse disco for pequeno ou for um cartão de memória
e houver um disco maior conectado, coloque os dados no disco maior. Isso também evita o desgaste do cartão.

Para mover um servidor existente para a pasta `/mnt/hdd/keptbox`, pare o serviço e rode, com Docker:

```sh
docker compose stop
docker compose run --rm kept move /mnt/hdd/keptbox
docker compose up -d
```

Ou com o serviço systemd (a pasta acima precisa pertencer ao usuário `kept`, e o serviço precisa ter
[permissão de escrita nela](#disks-and-the-systemd-service)):

```sh
sudo systemctl stop keptbox
sudo -u kept kept move --data-dir /srv/kept /mnt/hdd/keptbox
sudo systemctl start keptbox
```

O comando verifica o espaço disponível, copia tudo, compara cada byte e só então faz a troca.
Seu comando de inicialização continua igual: `./data` passa a guardar um pequeno arquivo que aponta para o novo local.
A cópia antiga fica lá até você removê-la com `kept move --remove-old`. Em um servidor novo com vários
discos, a primeira página do aplicativo web pergunta onde guardar os dados, a menos que você já tenha indicado a pasta
com `--data-dir` ou `KEPT_DATA_DIR`. `KEPT_ASK_DISK=true` faz essa pergunta mesmo assim, partindo da pasta indicada:
a imagem Docker já define essa opção, partindo de `/data` e oferecendo para escolha os discos que o compose.yml monta.

| Sistema de arquivos | Usar? | O que saber |
| --- | --- | --- |
| ext4, xfs, btrfs, ZFS | Sim, a melhor escolha | Donos, permissões e journal |
| NTFS | Sim | Bom para um disco compartilhado com o Windows. Não tem donos, então quem puder entrar na máquina consegue ler os arquivos. Testado com ambos os drivers do Linux, `ntfs3` e `ntfs-3g` |
| exFAT | Só se for necessário | Sem donos e sem journal: uma queda de energia ou desconectar o disco pode danificá-lo |
| FAT32 | Não | Não suporta arquivos maiores que 4 GB |
| NFS, SMB e outras unidades de rede | Não | O banco de dados não pode confiar nos bloqueios de rede e pode se corromper |

O próprio KeptBox testa o disco ao abrir o banco de dados. Se o disco não suportar o modo rápido, um
modo mais lento é usado, e isso aparece no log.

**Monte o disco na inicialização.** Adicione-o ao `/etc/fstab` com `nofail`, usando `UUID=`, para que ele mantenha
o mesmo caminho. Se o disco não estiver presente, o KeptBox não inicia e informa o motivo. Ele não cria um servidor vazio
no lugar. Com o serviço systemd, ele continua tentando e inicia assim que o disco aparecer. Se o disco
voltar em outro caminho, rode `kept move --found /new/path/keptbox`.

**Se o disco desconectar enquanto o servidor roda**, nada se perde. Os aplicativos e a página web avisam que
o disco não está disponível, nada é gravado no disco do sistema e tudo volta ao normal quando
o disco retornar.

**Um SSD para o banco de dados e um disco rígido para os arquivos (opcional).** Se você só tem um disco ou já guarda todo o KeptBox
em um disco grande, pule esta parte. Tudo continua na pasta de dados. Se tiver os dois, indique uma pasta no SSD em `KEPT_FAST_DIR`
e reinicie o servidor. Ele move o banco de dados para lá e depois as miniaturas das fotos. Seus arquivos ficam onde estão.
As listas, a pesquisa e a navegação pelas fotos passam a usar o SSD, e o disco rígido pode ficar em espera até alguém abrir um arquivo.

Com Docker, use este trecho no `compose.yml`.

```yaml
services:
  kept:
    volumes:
      - ./data:/data
      - /path/on/the/ssd/keptbox:/fast
    environment:
      KEPT_FAST_DIR: "/fast"
```

Com o serviço systemd, crie a pasta e passe-a para o usuário com `sudo install -d -o kept -g kept /ssd/keptbox`. Depois, rode
`sudo systemctl edit keptbox` e adicione estas linhas.

```ini
[Service]
Environment=KEPT_FAST_DIR=/ssd/keptbox
ReadWritePaths=/ssd/keptbox
```

As miniaturas ocupam cerca de meio megabyte por foto, ou uns 5 GB para 10 mil fotos. As cópias diárias do banco de dados ficam
junto dos seus arquivos. Assim, se um disco falhar, você não perde o banco de dados e as cópias ao mesmo tempo.

- As duas pastas formam um conjunto. Para fazer uma cópia à mão, pare o servidor e copie as duas. Se for rodar a cópia junto com o original,
  indique em `KEPT_FAST_DIR` a cópia da pasta do SSD. O KeptBox não inicia a cópia do servidor com o banco de dados do original.
- Se você remover a configuração, o banco de dados continua no SSD. Use `KEPT_FAST_DIR=off` para trazê-lo de volta à pasta de dados
  ou indique outra pasta para movê-lo para lá.
- Se a pasta não existir, o KeptBox não inicia e informa o motivo. Ele não começa com um banco de dados vazio.
- Antes de voltar a uma versão anterior à criação dessa opção, inicie o KeptBox uma vez com `KEPT_FAST_DIR=off`.
- Se você perder o SSD, seus arquivos e as cópias diárias do banco de dados estarão no outro disco. Pare o KeptBox, exclua o arquivo
  `.kept/fast` da pasta de dados, copie o arquivo mais recente de `.kept/backups` para `.kept/db.sqlite` e reinicie o KeptBox
  com `KEPT_FAST_DIR` apontando para uma pasta no novo SSD ou sem definir essa variável. Contas, compartilhamentos e configurações voltam a ser como eram naquele dia.
  Se usar o PostgreSQL do próprio KeptBox, exclua também `.kept/database` e crie o arquivo a partir da cópia com
  `kept database copy --from <copy> --to <data folder>/.kept/db.sqlite`. Você pode escolher o PostgreSQL de novo na página de administração.

**Vários discos como um só.** O KeptBox usa uma única pasta, então deixe o Linux juntar os discos: LVM, btrfs ou ZFS.
Com espelhamento, um disco pode falhar sem perda de dados, ao custo de metade do espaço. Juntos sem
espelhamento, a falha de um disco pode levar à perda de tudo. Espelhamento não é backup. O `mergerfs` e os compartilhamentos
do Unraid (`/mnt/user`) funcionam bem para os arquivos, mas não para o banco de dados. Se seus dados estiverem em um deles,
use `KEPT_FAST_DIR` para colocar o banco de dados no cache ou em um SSD.

<!-- #endregion which-disk -->

## 2. Primeiros passos {#_2-first-steps}

<!-- #region first-steps -->

1. Abra o endereço. Na primeira visita, o sistema pede para **criar a conta de administrador** e depois escolher como encontrar rostos nas fotos (a opção adequada para a memória do servidor já vem selecionada).
2. Adicione quem deve ter acesso em *Configurações → Conta → Administração → Pessoas → Adicionar pessoa*,
   com limite de armazenamento se quiser. Ninguém consegue criar conta por conta própria.
3. Opcional: adicione uma **chave de acesso** (*Configurações → Conta → Chaves de acesso*) para entrar com sua digital ou
   celular. Isso exige HTTPS com um nome de domínio: veja [Acessando de fora](#3-reaching-it-from-outside).

Arquivos copiados para `data/files/<username>/` por outros meios (gerenciador de arquivos, rsync, SMB)
aparecem em poucos segundos, e o mesmo vale para o que é colocado em um disco adicionado. Quando a própria pasta
é um compartilhamento de rede (NFS, SMB), o KeptBox procura alterações a cada 15 minutos.

<!-- #endregion first-steps -->

## 3. Acessando de fora {#_3-reaching-it-from-outside}

<!-- #region outside -->

Na sua rede de casa, `http://192.168.x.x:8080` funciona para tudo, exceto:

- **chaves de acesso**: os navegadores só permitem com um nome de domínio sobre HTTPS (ou `localhost`);
- **WebDAV no Explorador de Arquivos do Windows**: o Windows só envia senhas sobre HTTPS.

Escolha uma destas opções para acessar de fora de casa e ter HTTPS:

> [!NOTE]
> Depois que um navegador acessa o KeptBox por HTTPS, o KeptBox informa a ele (via HSTS, por um ano)
> para nunca mais usar `http://` simples nesse endereço. Voltar esse mesmo nome de host para
> HTTP simples depois não vai funcionar nesses navegadores; use outro nome (ou o endereço IP)
> para HTTP simples. Outros nomes do seu domínio não são afetados.

> [!WARNING]
> Todas as opções abaixo definem `KEPT_TRUST_PROXY=true`: com isso, o KeptBox confia no que o proxy diz
> sobre de onde vem uma requisição. Não deixe nada além do proxy alcançá-lo: `ports: ["127.0.0.1:8080:8080"]`
> no `compose.yml`, ou `KEPT_LISTEN=127.0.0.1:8080` sem Docker. Se ficar aberto, qualquer pessoa na mesma rede
> poderia preencher esse cabeçalho por conta própria e burlar a espera após senhas incorretas.
> Se o seu celular também usa o endereço de casa diretamente, a porta precisa ficar aberta na sua rede:
> nesse caso, tudo depende de quem está nessa rede.

### Tailscale (mais simples, privado) {#tailscale-simplest-private}

Apenas seus próprios dispositivos conseguem acessar, e nenhuma porta precisa ser aberta. No painel de administração do Tailscale,
ative MagicDNS e os certificados HTTPS; depois, no servidor, rode:

```sh
tailscale serve --bg 8080
```

O KeptBox agora está em `https://<machine>.<tailnet>.ts.net` nos seus dispositivos, na porta HTTPS
normal: sem `:8080` no endereço e sem usar o IP do Tailscale. (Com porta, você acessa o HTTP simples
do KeptBox e os navegadores mostram `ERR_SSL_PROTOCOL_ERROR`.) `tailscale serve status` mostra o que
está sendo servido. Defina:

```sh
KEPT_TRUST_PROXY=true
KEPT_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
```

### Cloudflare Tunnel (público, sem abrir portas) {#cloudflare-tunnel-public-no-open-ports}

Crie um túnel para `http://localhost:8080` com `cloudflared` e dê um nome de host a ele. Defina
`KEPT_TRUST_PROXY=true` e `KEPT_PUBLIC_URL=https://your.hostname`.

> [!NOTE]
> No plano gratuito da Cloudflare, uma única requisição pode ter no máximo 100 MB. Envios pelo aplicativo
> web não são afetados, pois são mandados em partes de 32 MB. Já um envio único por WebDAV maior que
> 100 MB falha pelo túnel. Use o aplicativo web ou o Tailscale nesses casos.

### Seu próprio domínio com Caddy {#your-own-domain-with-caddy}

O Caddy obtém e renova o certificado sozinho. Aponte o DNS do seu domínio para o servidor e abra as
portas 80 e 443. Depois, use [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile):

```
kept.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Defina `KEPT_TRUST_PROXY=true` e `KEPT_PUBLIC_URL=https://kept.example.com`.

### Seu próprio domínio com nginx {#your-own-domain-with-nginx}

Use [`deploy/nginx/keptbox.conf`](../deploy/nginx/keptbox.conf). Os padrões do nginx não
servem bem para um servidor de arquivos, e estas linhas desse arquivo são essenciais:

| Configuração | Motivo |
|---|---|
| `client_max_body_size 0` | O padrão (1 MB) recusa quase todo envio |
| `proxy_request_buffering off` | Os envios passam direto em fluxo, sem serem gravados antes no proxy |
| `proxy_buffering off` | Atualizações em tempo real e downloads fluem sem retenção |
| `proxy_read_timeout 1h` | Envios longos e conexões ociosas de atualizações em tempo real |
| `proxy_set_header Host $host` | Chaves de acesso e links precisam do nome de host real |
| `proxy_set_header X-Forwarded-Proto $scheme` | Cookies seguros e chaves de acesso precisam saber que é HTTPS |
| `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for` | O KeptBox precisa saber de onde vem cada requisição para impor uma espera entre tentativas de adivinhar a senha e distinguir um celular em casa de outro fora de casa |

Defina `KEPT_TRUST_PROXY=true` e `KEPT_PUBLIC_URL=https://kept.example.com`.

As duas configurações foram testadas na frente de um servidor em execução: envios de 200 MB (web e
WebDAV), atualizações em tempo real, cookies seguros, chaves de acesso e endereços corretos de clientes com um
`X-Forwarded-For` forjado.

<!-- #endregion outside -->

## 4. Conectando gerenciadores de arquivos e rclone (WebDAV) {#_4-connecting-file-managers-and-rclone-webdav}

<!-- #region webdav -->

Em *Configurações → Arquivos → Senhas de aplicativo (WebDAV)*, crie uma senha para cada dispositivo. Você recebe o
endereço do servidor (`https://…/dav/`), seu nome de usuário e a senha. A senha da sua conta
não funciona no WebDAV.

- **Windows:** Explorador de Arquivos → Este Computador → Mapear unidade de rede → "Conectar a um site…".
  Somente HTTPS.
- **macOS:** Finder → Ir → Conectar ao Servidor (⌘K).
- **Linux:** Dolphin: `webdavs://host/dav/`; Nautilus, *Outros locais*: `davs://host/dav/`.
- **rclone:** `rclone config` → WebDAV → fornecedor **`owncloud`**. Com esse fornecedor, as datas dos arquivos
  são mantidas e as alterações são detectadas com segurança. Com "other", o rclone compara apenas os tamanhos.

Excluir arquivos pelo WebDAV os move para a lixeira, para que qualquer engano de um cliente possa ser desfeito.

<!-- #endregion webdav -->

## 5. Backups {#_5-backups}

<!-- #region backups -->

Faça backup de toda a pasta de dados. Ela guarda seus arquivos (`files/`) e o estado do KeptBox
(`.kept/`: banco de dados, versões antigas e lixeira).

1. Crie uma cópia consistente do banco de dados, de forma segura com o KeptBox em execução:
   ```sh
   docker compose exec kept kept backup          # Docker
   sudo -u kept kept backup --data-dir /srv/kept # systemd
   ```
   O comando mostra o caminho da cópia (dentro de `.kept/backups/`).
2. Depois, copie a pasta de dados com qualquer ferramenta de backup, como o restic:
   ```sh
   restic -r /mnt/backup/kept backup ./data
   ```

Os arquivos são arquivos comuns, então também podem ser restaurados separadamente com qualquer ferramenta. Para restaurar
tudo: pare o KeptBox, recoloque a pasta de dados no lugar e substitua `.kept/db.sqlite`
pela cópia do passo 1 (se usar `KEPT_FAST_DIR`, exclua também `.kept/fast`). No PostgreSQL, a cópia é um arquivo `.keptdump.gz`: importe-o em um banco
vazio com `kept database copy --from <copy> --to postgres://…`.

<!-- #endregion backups -->

### Backups pelo aplicativo web {#backups-from-the-web-app}

<!-- #region backups-web -->

Um administrador adiciona os locais em *Administração → Armazenamento e backup*: outro disco neste servidor ou
qualquer um dos cerca de 70 serviços de nuvem do [rclone](https://rclone.org). Depois, cada pessoa ativa o próprio
backup em *Configurações → Arquivos → Backup* e escolhe o local. Os backups rodam toda noite no horário definido pelo
administrador (03:00 por padrão, no horário do servidor) e enviam apenas o que é novo ou
foi alterado. A janela de Backup mostra quanto espaço cada local tem e o andamento da execução.

**Em um disco**, o backup fica em arquivos comuns que abrem sem o KeptBox; arquivos excluídos e alterados são mantidos por
30 dias. Criptografar é opcional. **Na nuvem**, ele é sempre criptografado, com uma frase secreta que só você conhece.

**Outras nuvens.** Rode `rclone config` uma vez no servidor, com o mesmo usuário que roda o KeptBox. O serviço passa a
aparecer em Administração → Armazenamento e backup → Um serviço de nuvem. O rclone fala diretamente com o serviço, então
nada precisa ser montado como disco. Se o servidor não tiver navegador, responda `n` quando o rclone perguntar se pode
usar um. Ele vai indicar qual comando rodar em um computador com navegador.

**Com Docker**, o rclone já vem na imagem. Rode este comando na pasta onde está o `compose.yml`.

```sh
docker compose exec kept rclone config
```

Se você iniciou o KeptBox de outra forma (CasaOS, Umbrel, `docker run`), rode `docker exec -it <container> rclone config`.
As configurações e os dados de acesso ao serviço ficam em `.kept/rclone` na pasta de dados. Assim, você não perde nada
disso ao trocar a imagem ou rodar `kept move`.

Para usar as configurações atuais do rclone, monte a **pasta** inteira, em vez de montar só o `rclone.conf`,
e indique onde está o arquivo, como no exemplo abaixo.

```yaml
    volumes:
      - /path/to/rclone:/rclone
    environment:
      RCLONE_CONFIG: /rclone/rclone.conf
```

O usuário que roda o KeptBox (uid 1000, a menos que você defina outro em `KEPT_UID`) precisa ter permissão para gravar
nessa pasta. Sempre que renova o acesso, o rclone substitui o arquivo antigo por um novo. Como não dá para substituir
um arquivo montado sozinho, o backup pararia de funcionar assim que o acesso expirasse.

**Recuperando arquivos.** Na janela de Backup, escolha Restaurar e uma data. Os arquivos voltam como uma nova pasta
em Meus arquivos, sem alterar nada do que está lá agora. Em um servidor novo ou após reinstalar: adicione o mesmo
local, abra a janela de Backup, escolha Restaurar um backup anterior e digite a frase secreta. Um
backup na nuvem só pode ser aberto com a frase secreta: guarde-a em outro lugar, fora deste servidor.
Uma cópia comum em disco dispensa a frase secreta. Após a reinstalação, os arquivos ficam na pasta `<your username>/files` do disco,
de onde você pode copiá-los de volta manualmente. O KeptBox mantém essa pasta intacta e salva a cópia da nova conta ao lado dela.

Um backup dos seus arquivos não inclui contas, compartilhamentos, lixeira nem versões antigas. Para isso, guarde também uma cópia do
banco de dados (`kept backup`).

<!-- #endregion backups-web -->

## 6. Atualização e reversão {#_6-updating-and-rolling-back}

<!-- #region updating -->

O KeptBox consulta o GitHub uma vez por dia para saber se saiu uma versão mais nova, a menos que você desative isso na
configuração inicial ou na página Administração (ou inicie com `KEPT_UPDATE_URL=off`). Nenhum dado do
seu servidor é enviado: o GitHub só vê que algum servidor consultou, e de qual endereço. Um
administrador vê a nova versão em uma linha discreta ao lado da versão no rodapé da barra lateral e
em *Administração → Servidor → Atualizações*. Apenas uma correção de falha de segurança aparece como uma faixa no topo de todas as
páginas. Só versões assinadas com a chave embutida no KeptBox são aceitas.

Com Docker, a imagem é atualizada na pasta onde está o `compose.yml`:

```sh
docker compose pull && docker compose up -d
```

Sem Docker, quando o usuário que roda o KeptBox tem permissão para substituir o programa, **Atualizar agora** na
página Administração instala a atualização após pedir sua senha e reinicia o KeptBox automaticamente. Com a unidade systemd
acima isso não é permitido de propósito: o programa pertence ao root e o serviço só pode gravar seus dados.
Nesse caso, a página mostra os comandos:

```sh
sudo kept update --check    # apenas informa se há uma versão mais nova
sudo kept update
sudo systemctl restart keptbox
```

Uma atualização pode pular qualquer número de versões. Antes de alterar o banco de dados, o KeptBox salva uma
cópia em `.kept/backups/db-v<old version>-<time>.sqlite`. Um banco gravado por uma versão mais nova
nunca é aberto por uma versão mais antiga: em vez disso, o servidor recusa iniciar.

Para reverter com Docker: pare o KeptBox, copie esse backup por cima de `.kept/db.sqlite` e inicie a
imagem anterior.

`kept update` instala apenas uma versão mais nova. O novo binário é testado antes de substituir o antigo,
e o antigo permanece ao lado dele. O comando não reinicia o servidor para você. `--from` indica
outro manifesto, inclusive um arquivo local, para um servidor sem internet.

Para voltar atrás sem Docker, pare o servidor primeiro:

```sh
sudo systemctl stop keptbox
sudo kept update --rollback --data-dir /srv/kept
sudo chown -R kept:kept /srv/kept/.kept    # o que o root restaurou volta a pertencer ao serviço
sudo systemctl start keptbox
```

Se a nova versão tiver atualizado o banco de dados, o comando para e explica. Adicione `--restore-database` para
colocar de volta a cópia feita antes da atualização: contas, compartilhamentos e configurações alterados desde então também
voltam. Os dispositivos desconectados desde então continuam desconectados. Senhas de app e links excluídos continuam
inválidos, e quem foi removido de uma pasta continua sem acesso a ela. As senhas atuais são mantidas. As fotos que você
moveu para a pasta bloqueada desde então voltam ao lugar de origem. Mova essas fotos para a pasta bloqueada de novo. Os arquivos
adicionados depois ficam no disco e a próxima varredura os encontra. O banco atual fica ao lado como `.before-rollback-<time>`.

Se você restaurar uma cópia do banco de dados manualmente, tudo volta a ser como no dia da cópia, inclusive os dispositivos,
links e senhas. Confira tudo isso depois de iniciar o servidor.

Dois servidores não podem rodar na mesma pasta de dados: o segundo recusa iniciar.

<!-- #endregion updating -->

## 7. Configurações {#_7-settings}

<!-- #region settings -->

Todas as configurações têm padrões funcionais. Defina-as como variáveis de ambiente (ou veja `kept serve -h`
para os parâmetros de linha de comando).

Uma opção liga/desliga aceita `on` e `off`, ou `true`, `false`, `yes`, `no`, `1` e `0`. O servidor avisa ao iniciar qual configuração não
conseguiu ler e o que usa no lugar. Apenas as duas que decidem quando algo é excluído, `KEPT_TRASH_DAYS` e `KEPT_VERSION_DAYS`, impedem a
inicialização até que sejam um número.

| Variável | Padrão | Significado |
|---|---|---|
| `KEPT_DATA_DIR` | `./data` (`/data` no Docker) | Onde ficam os arquivos e o estado |
| `KEPT_FAST_DIR` | — | Pasta em um disco rápido (SSD) para o banco de dados e as miniaturas. Os arquivos continuam na pasta de dados. Use `off` para trazer o banco e as miniaturas de volta (veja [Qual disco usar](#which-disk)) |
| `KEPT_LISTEN` | `:8080` | Endereço e porta |
| `KEPT_TRUST_PROXY` | `false` | Confiar nos cabeçalhos `X-Forwarded-*` de um proxy reverso |
| `KEPT_PUBLIC_URL` | — | Endereço externo, ex.: `https://kept.example.com`: tratado como HTTPS para cookies e chaves de acesso |
| `KEPT_SCAN_INTERVAL` | `auto` | Verifica tudo em busca de alterações feitas fora do KeptBox. Com `auto`, verifica tudo uma vez por dia. A cada 15 minutos, verifica só o que não pode monitorar, como compartilhamentos de rede e pools de discos (estes só enquanto alguém usa o KeptBox). Ou defina um intervalo, como `12h` (`0` = nunca) |
| `KEPT_WATCH` | `true` | Detecta alterações na pasta de dados e em discos adicionados em poucos segundos |
| `KEPT_PREVIEW_WORKERS` | até 4, conforme o número de CPUs; com menos de 4 GB de memória, metade das CPUs, de 2 a 4 | Miniaturas e listagens de arquivos compactados ao mesmo tempo |
| `KEPT_VERSION_DAYS` | `90` | Por quantos dias manter versões antigas de arquivos (as 3 mais novas de cada arquivo ficam sempre; `0` = para sempre) |
| `KEPT_TRASH_DAYS` | `30` | Excluir itens na lixeira após essa quantidade de dias (`0` = nunca) |
| `KEPT_DISKS` | — | Outras pastas no servidor, exibidas em somente leitura para uma conta, ex.: `alice:Photos=/mnt/hdd/Photos;bob:Backup=/mnt/usb` (veja [Outros discos](#other-disks)) |
| `KEPT_DISK_ROOTS` | `/mnt:/media:/run/media:/srv:~` | Onde discos e pastas de backup podem ser escolhidos no aplicativo web |
| `KEPT_BACKUP_TARGETS` | — | Para onde os usuários podem enviar backups criptografados, ex.: `disk=/mnt/usb/backup;cloud=rclone:mycloud:KeptBox` (veja [Backup](#backup)) |
| `KEPT_UPDATE_URL` | o manifesto de versões no GitHub | Onde a versão mais nova é consultada uma vez por dia. `off`: nunca. Administradores também podem desativar no aplicativo web |
| `KEPT_DROPBOX_APP_KEY` | — | Chave de um aplicativo do Dropbox, para importar arquivos do Dropbox (Configurações, Importar arquivos). Só a chave: o login usa PKCE e a pessoa cola o código mostrado pelo Dropbox, então não é preciso configurar segredo nem endereço de redirecionamento (ADR 0037). Registre um aplicativo com escopo `files.content.read` e `files.metadata.read` |
| `KEPT_FACES` | ativado quando há Python e OpenCV | `off` desativa a detecção de rostos em fotos |
| `KEPT_DATABASE` | — | Vazio: SQLite na pasta de dados. Ou `postgres://user:password@host/name` (veja [PostgreSQL em vez de SQLite](#postgresql-instead-of-sqlite)) |
| `KEPT_HELPERS` | ativado (Linux, x86-64) | `off`: não baixa ffmpeg, Python nem OpenCV por conta própria (veja [Rostos e miniaturas de vídeos e PDFs](#faces-and-pictures-of-videos-and-pdfs)) |
| `KEPT_FACES_PYTHON` | o baixado automaticamente; senão `python3` | O Python usado para detectar rostos |
| `KEPT_FRAMES` | ativado quando há ffmpeg/pdftoppm | `off` desativa miniaturas de vídeos e PDFs |
| `KEPT_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `KEPT_LOG_FORMAT` | `text` | `text` ou `json` |

<!-- #endregion settings -->

### PostgreSQL em vez de SQLite {#postgresql-instead-of-sqlite}

<!-- #region postgres -->

O SQLite, que vem por padrão, não precisa de nada e dá conta tranquilamente de uma família ou de um pequeno escritório. O PostgreSQL é indicado para
muitas pessoas usando ao mesmo tempo, ou quando ele já está rodando no servidor.

**O KeptBox configura.** Onde o PostgreSQL estiver instalado, escolha PostgreSQL na configuração inicial (ou na página de administração
depois) e deixe "O KeptBox configura" selecionado: não precisa digitar nada. O KeptBox cria o banco em
`.kept/postgres` dentro da pasta de dados, inicia e para junto com ele e acessa o banco
apenas por um socket em uma pasta que nenhum outro usuário consegue abrir; nada escuta na rede. Ele é copiado
todo dia junto com os outros backups de banco de dados em `.kept/backups/`. A imagem Docker já vem com o PostgreSQL 17; em
outra máquina, instale pelo pacote do sistema (`sudo apt install postgresql` no Debian e
Ubuntu, `sudo dnf install postgresql-server` no Fedora) e clique em "Procurar novamente". O KeptBox não roda
como root, e o PostgreSQL também não: rode o KeptBox com um usuário próprio (a unidade systemd e a imagem Docker
já fazem isso). As mensagens dele vão para `.kept/postgres.log`.

O banco permanece na versão principal do PostgreSQL em que foi criado: sistemas que trazem uma versão mais nova
mantêm a antiga ao lado (Debian e Ubuntu fazem isso), ou o KeptBox avisa na inicialização de qual versão precisa.
`KEPT_POSTGRES_BIN` indica a pasta dos programas do PostgreSQL se eles estiverem em um local incomum. Para copiar
a pasta de dados para outra máquina, pare o servidor primeiro: uma pasta de banco copiada enquanto ele roda
não serve como backup (as cópias diárias em `.kept/backups/` servem).

**Um servidor que já está rodando.** Quando o PostgreSQL já existe e já tem rotina de backup, ou quando o banco precisa ficar
em outra máquina, dê ao KeptBox um banco vazio só dele (a tela de configuração já preenche o servidor se houver um
respondendo nesta máquina):

```sh
sudo -u postgres createuser -P kept && sudo -u postgres createdb -O kept kept
```

Depois, escolha-o no aplicativo web: a configuração inicial pergunta antes da primeira conta, explicando para que cada opção serve;
o KeptBox testa o endereço e o guarda em `.kept/database` (legível apenas pelo próprio usuário). Ou informe o endereço
na inicialização do servidor, o que tem prioridade e pula essa pergunta:

```sh
KEPT_DATABASE=postgres://kept:password@localhost/kept kept serve
```

Os arquivos continuam na pasta de dados; só contas, compartilhamentos e configurações vão para o PostgreSQL. A pasta de
dados e o banco ficam vinculados na primeira inicialização: tentar usar o banco de outra pasta, ou um banco vazio
onde antes havia um, interrompe a inicialização com uma mensagem (`--new-data` refaz o vínculo).

Para migrar entre os dois depois: acesse a página de administração, em Servidor → Banco de dados, usando sua senha. O servidor reinicia,
copia tudo sem atender requisições, verifica cada tabela e só então passa a usar a cópia;
o banco antigo não é alterado (o arquivo do SQLite vai para `.kept/backups/`). Se der erro, o banco
em uso continua valendo e a página de administração explica o motivo. Se `KEPT_DATABASE` estiver definida, mude nela; ou, com o
servidor parado (a origem não é alterada e todas as tabelas são verificadas):

```sh
kept database copy --to postgres://kept:password@localhost/kept   # SQLite para PostgreSQL
KEPT_DATABASE=postgres://… kept database copy --to new.sqlite     # PostgreSQL para SQLite
```

Depois, inicie com (ou sem) `KEPT_DATABASE`; no caso do SQLite, coloque o novo arquivo em `.kept/db.sqlite`. O índice de busca
dentro dos arquivos é recriado a partir dos arquivos na próxima inicialização. Backups antes de uma atualização, a cópia diária e
`kept backup` geram arquivos `.keptdump.gz` no PostgreSQL, gravados pelo próprio KeptBox (sem precisar de `pg_dump`).

<!-- #endregion postgres -->

### Rostos e miniaturas de vídeos e PDFs {#faces-and-pictures-of-videos-and-pdfs}

<!-- #region faces -->

Não é preciso instalar nada. No Linux em x86-64, o KeptBox baixa o que precisa uma única vez, na primeira inicialização, dentro da
pasta de dados (`.kept/helpers`, cerca de 185 MB para baixar): seu próprio Python com OpenCV e PDFium, além do ffmpeg.
Cada arquivo é conferido com um SHA-256 gravado no KeptBox (ADR 0041). Enquanto isso — ou sem internet —
todo o resto funciona normalmente, e ele tenta de novo a cada hora. A imagem Docker já traz tudo incluído.

Em um Raspberry Pi (arm64) sem Docker, nada é baixado automaticamente: instale os pacotes do sistema e reinicie o KeptBox:
`sudo apt install ffmpeg poppler-utils python3-opencv`.

A configuração inicial pergunta como encontrar rostos, e a página de Administração traz a mesma escolha em *Fotos e pesquisa*, e o aplicativo Android também tem a mesma escolha em Administração: *Desativado*, *Leve (SFace)*, livre para qualquer uso, usando cerca de 0,5 GB de memória enquanto novas fotos são lidas, ou *Mais preciso (ArcFace)*, melhor para diferenciar pessoas, com cerca de 1,2 GB e 174 MB extras para baixar, e pesos liberados apenas para uso não comercial. A opção adequada para a memória do servidor já vem selecionada: Desativado abaixo de 3 GB, Leve abaixo de 8 GB e ArcFace a partir de 8 GB. A memória é liberada 5 minutos após a última foto nova.

`KEPT_HELPERS=off` desativa o download automático; nesse caso, são usadas as ferramentas do sistema (`ffmpeg`, `pdftoppm`, `python3` com
OpenCV 4.8 ou superior para o detector mais preciso, 4.10 ou superior para texto), e `KEPT_FACES_PYTHON` permite indicar outro Python.

### Texto nas fotos {#text-in-photos}

Desativado até você ativar: *Administração → Fotos e pesquisa*. O KeptBox então lê o que está escrito nas fotos, como recibos, placas e capturas de tela, para que a pesquisa as encontre. A leitura é feita no seu servidor, com o mesmo Python e OpenCV dos rostos; `KEPT_FACES=off` deixa os dois de fora.

- Baixa 13 MB uma vez, do Hugging Face, conferidos com um SHA-256 gravado no KeptBox.
- Usa de 0,4 a 0,7 GB de memória enquanto lê, não ao mesmo tempo que os rostos, e a devolve depois.
- Uma foto leva cerca de um segundo em quatro processadores, mais quando está cheia de texto: uma biblioteca grande leva horas, ou dias em uma máquina pequena. Quem estiver usando
  o servidor naquele momento tem prioridade. Fotos novas são lidas conforme chegam.
- Só idiomas escritos com letras latinas. O cofre e a pasta bloqueada nunca são lidos.
- Desativado de novo, nada mais é lido; o que foi lido antes continua sendo encontrado.

<!-- #endregion faces -->

### Outros discos {#other-disks}

<!-- #region disks -->

O jeito mais fácil é pelo aplicativo web: *Administração → Armazenamento e backup → Anexar um disco*. Você escolhe uma
pasta dentro de `/mnt`, `/media`, `/run/media` ou `/srv` (defina outras com `KEPT_DISK_ROOTS`, separadas por
`:`), como ela aparece (uma pasta compartilhada com os arquivos do disco como estão, ou uma pasta para cada pessoa), quem pode acessá-la,
se apenas lê ou também grava, e um limite para quem grava. Um disco assim mantém uma pasta `.keptbox`
na raiz enquanto recebe gravações: os envios em andamento e sua própria lixeira. Os arquivos dele não entram no
backup noturno. Veja [ADR 0044](adr/0044-disks-of-their-own.md). Os locais de backup são escolhidos do mesmo jeito.

O disco principal também está na lista: a pasta pessoal (`~`) do usuário com que o KeptBox é executado, sem as pastas ocultas. Ali mesmo você pode criar uma pasta nova.

O disco em que estão os dados do próprio KeptBox também pode ser anexado inteiro, com tudo o que já tem. A pasta que contém os dados fica de fora: não aparece, e nada pode ser criado, renomeado ou excluído no seu lugar. Um local de backup continua sem poder conter a pasta de dados, e nenhum disco pode ficar dentro dela.

#### Um servidor WebDAV ou uma nuvem como disco {#a-webdav-server-or-a-cloud-as-a-disk}

Um disco é uma pasta no servidor. Um servidor WebDAV, outro KeptBox ou uma das nuvens que o [rclone](https://rclone.org) conhece vira um quando o rclone o monta ali. Uma vez, com o remoto adicionado pelo `rclone config`, como o usuário com que o KeptBox roda:

```sh
sudo mkdir /mnt/remote && sudo chown "$USER" /mnt/remote
rclone mount myremote: /mnt/remote --vfs-cache-mode writes --daemon
```

Depois anexe `/mnt/remote` em *Administração → Armazenamento e backup*. Enquanto a montagem não está ativa, a pasta fica vazia: o disco aparece como desconectado e nada nele conta como excluído. Mudanças feitas do outro lado aparecem em até 15 minutos, não em segundos, e pastas grandes listam mais devagar do que num disco do servidor. Para montá-lo a cada início, rode o mesmo `rclone mount` sem `--daemon` a partir de um serviço systemd que inicie antes do KeptBox.

#### Discos e o serviço systemd {#disks-and-the-systemd-service}

O serviço só pode gravar em `/srv/kept`. Libere cada outro disco em que ele precisar gravar — seja para os dados, para um disco anexado ou
para backups: rode `sudo systemctl edit keptbox`, adicione estas linhas com a pasta do seu disco e reinicie o serviço.

```ini
[Unit]
RequiresMountsFor=/mnt/hdd

[Service]
ReadWritePaths=/mnt/hdd
```

#### Discos pelas configurações {#disks-from-the-settings}

`KEPT_DISKS` mostra uma pasta que fica em outro lugar, como `/mnt/hdd/Photos`, como uma
pasta principal de uma conta. Você pode navegar, ver prévias, baixar e compartilhar, e ela
não conta na cota. **Um disco configurado assim é somente leitura:** o KeptBox nunca altera nada
ali, então enviar, renomear, mover ou excluir é recusado. Alterações feitas ali por outros programas
aparecem em poucos segundos. A primeira varredura lê todos os arquivos
para calcular seus hashes, o que pode levar horas em um disco grande; enquanto isso, o disco já pode ser usado.
Se o disco não estiver montado, a pasta continua listada e os arquivos simplesmente não abrem
até ele voltar. Veja [ADR 0014](adr/0014-attached-disks.md).

<!-- #endregion disks -->

### Backup {#backup}

<!-- #region backup-targets -->

`KEPT_BACKUP_TARGETS` oferece aos usuários um local para backups, em *Configurações → Arquivos → Backup*: uma pasta em
outro disco ou uma nuvem via [rclone](https://rclone.org). Em um disco, o backup é uma cópia simples
de arquivos comuns em `<target>/<username>/files/`, com arquivos excluídos e alterados
mantidos por 30 dias em `.deleted/`; criptografar é opcional. Na nuvem, é sempre criptografado.

Para usar uma nuvem, instale o rclone no servidor (ele já vem na imagem do Docker) e rode `rclone config` uma vez para adicionar um remoto
(aqui chamado `mycloud`) com o mesmo usuário que roda o KeptBox. Com Docker, use `docker compose exec kept rclone config`. Depois, defina
`KEPT_BACKUP_TARGETS=cloud=rclone:mycloud:KeptBox`.

Para restaurar um backup criptografado, mesmo em uma máquina nova, bastam o destino e a frase secreta:

```sh
kept restore --target /mnt/usb/backup --to /some/empty/folder
kept restore --target rclone:mycloud:KeptBox --to /some/empty/folder
```

Arquivos danificados ou ausentes no local de backup não impedem a restauração. Os demais são restaurados, e o arquivo `Not brought back.txt`
fica junto deles e lista os que faltaram. Para evitar isso, a cada backup o KeptBox lê alguns arquivos
do local e reenvia os que se perderam. A janela de Backup avisa quando isso acontece.

Se o local não aceitar um arquivo, ele fica fora do backup e a janela de Backup mostra o nome. É o caso de arquivos de mais de 4 GB em discos FAT32 ou,
em cópias simples, de nomes com sinais como `:` ou `?` em discos formatados para Windows (exFAT, FAT32). O backup criptografado aceita qualquer nome.

Lixeira, versões antigas e links compartilhados não entram no backup. Veja
[ADR 0019](adr/0019-encrypted-backup.md).

<!-- #endregion backup-targets -->

### Perda do login em duas etapas {#lost-two-factor-sign-in}

<!-- #region lost-2fa -->

Para alguém que perdeu o celular e os códigos de recuperação: rode `kept reset-2fa <username>` no
servidor (com `--data-dir`, ou dentro do contêiner).

<!-- #endregion lost-2fa -->

## 8. Solução de problemas {#_8-troubleshooting}

<!-- #region troubleshooting -->

**"o disco com os dados é somente leitura".** Em NTFS, o Windows pode ter deixado o disco marcado como em
uso: desative a Inicialização Rápida, desligue o Windows por completo ou rode `chkdsk`. Em ext4 e outros, o Linux faz
isso após erros de disco: verifique o disco com `fsck`.

**"o banco de dados está danificado".** Isso geralmente acontece após uma queda de energia. Seus arquivos são arquivos comuns e
não são afetados. A mensagem indica a cópia diária mais recente em `.kept/backups`: copie-a por cima de
`.kept/db.sqlite` e remova os arquivos `-wal` e `-shm` ao lado dela. Sete cópias diárias são mantidas.
Tudo volta a ser como era naquele dia. Dispositivos desconectados desde então voltam a ter acesso, links e senhas de app
excluídos voltam a funcionar e, se você mudou a senha, a antiga volta a valer. Confira tudo isso.

**O disco está completamente cheio.** Você ainda consegue entrar: o KeptBox reserva 80 MB para isso e libera esse espaço
quando o disco enche. Exclua arquivos e esvazie a lixeira, e a reserva volta a ser separada.

- **"Chaves de acesso exigem abrir o servidor pelo nome de domínio com HTTPS"**: você está usando
  um endereço IP ou HTTP simples. Use uma das opções em [Acessando de fora](#3-reaching-it-from-outside).
- **Desconectado logo após entrar, atrás de um proxy**: o proxy informa HTTPS, mas o
  navegador usa HTTP (ou o contrário). Verifique `KEPT_PUBLIC_URL` e se o proxy
  envia `X-Forwarded-Proto`.
- **O app Android mostra Offline depois que o servidor foi reinstalado**: agora é outro servidor, e o app não envia nada para um endereço de casa que não conhece. Saia em *Configurações* e entre novamente.
- **Envios param em 1 MB atrás do nginx**: está faltando `client_max_body_size 0`.
- **Atualizações em tempo real não chegam atrás do nginx**: está faltando `proxy_buffering off`.
- **"cannot watch every folder" no log**: árvores de pastas muito grandes atingem o limite do Linux para
  pastas monitoradas. Aumente-o (`sudo sysctl fs.inotify.max_user_watches=1048576`); até lá,
  o KeptBox procura alterações ali a cada 15 minutos.
- **"withholding removals" no log**: muitos arquivos sumiram de uma vez e o KeptBox
  recusou esquecê-los, caso o disco não estivesse montado. Se você realmente os excluiu,
  a próxima varredura depois que o armazenamento voltar confirma a remoção. Veja
  [ADR 0004](adr/0004-changes-outside-keptbox.md).
- **"O KeptBox não tem permissão para isso no disco do servidor"**: o arquivo ou a pasta pertence a outro usuário no
  servidor. Isso acontece quando outro programa coloca arquivos lá, geralmente um contêiner que roda como root (um
  programa para baixar música, por exemplo). Passe-os para o usuário com que o KeptBox roda, uid 1000 no Docker, a
  menos que `KEPT_UID` indique outro: `sudo chown -R 1000:1000 /path/to/the/folder`. Para que isso não volte a
  acontecer, faça esse contêiner rodar como o mesmo usuário (`user: "1000:1000"` no arquivo compose dele, ou com `PUID` e `PGID`).
- **Um disco rígido que nunca para de girar**: sem ninguém usando, o KeptBox deixa os discos em paz, exceto por uma
  verificação completa por dia. Se `KEPT_SCAN_INTERVAL` estiver definido com um intervalo curto, remova essa configuração. Um pool de discos
  (compartilhamentos do Unraid, mergerfs) não avisa o que muda, então o KeptBox o verifica a cada 15 minutos, mas só enquanto alguém usa o KeptBox.
  Se todas as alterações passarem pelo pool ou pelo KeptBox, basta usar `KEPT_SCAN_INTERVAL=24h`. Você define no sistema quando o disco entra em espera,
  por exemplo, com `hdparm -S`. Um backup ou outro programa pode mantê-lo acordado.
- **O disco rígido sai do modo de espera sempre que você abre o KeptBox**: o banco de dados está nesse disco. Se a máquina tiver um SSD, mova o banco para lá
  (`KEPT_FAST_DIR`, veja [Qual disco usar](#which-disk)).
- **"O servidor está ficando sem espaço em disco"**: envios são recusados quando sobram menos de
  512 MB livres, para garantir que o banco de dados sempre possa ser gravado.
- Veja o log com `docker compose logs -f` ou `journalctl -u keptbox -f`.

<!-- #endregion troubleshooting -->
