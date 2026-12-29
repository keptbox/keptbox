---
description: "Mantenha as pastas do seu computador Windows, macOS ou Linux iguais às do seu servidor KeptBox: instale o programa para desktop, escolha pastas, arquivos sob demanda."
---

# No seu computador

O programa para computador mantém as pastas do seu computador iguais às do seu servidor, ou apenas faz backup delas. É para Windows e Linux, em PCs com processador Intel ou AMD, e para Macs. Também há o aplicativo web e os seus arquivos como uma [unidade de rede](/use/webdav).

<Shot name="computer" alt="O programa para computador enquanto mantém as pastas iguais" />

## Instalar no Windows {#install-it-on-windows}

Para Windows 10 ou mais recente.

1. Baixe o [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe) e abra-o.
2. O Windows ainda não conhece o instalador e diz "O Windows protegeu o seu PC". Clique em **Mais informações** e depois em **Executar mesmo assim**.
3. O KeptBox é instalado na sua conta e abre. Não precisa de administrador.

## Instalar no Mac {#install-it-on-a-mac}

Para macOS 13 ou mais recente, em Macs com processador Apple ou Intel.

1. Baixe o [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg), abra-o e arraste o **KeptBox** para **Aplicativos**.
2. Abra o KeptBox em Aplicativos. O macOS ainda não o conhece e diz que ele não foi aberto. Clique em **Concluído**, não em *Mover para o Lixo*.
3. Abra **Configurações do Sistema → Privacidade e Segurança**, desça até *"KeptBox" foi bloqueado* e clique em **Abrir mesmo assim**. O macOS pode pedir isso novamente a cada nova versão que você baixar.

## Instalar no Linux {#install-it}

| Seu sistema | Arquivo | Como |
|---|---|---|
| Qualquer Linux | [KeptBox-x86_64.AppImage](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.AppImage) | Torne-o executável e abra-o |
| Debian 12, Ubuntu 22.04, Mint 21 e mais recentes | [KeptBox-amd64.deb](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-amd64.deb) | `sudo apt install ./KeptBox-amd64.deb` |
| Fedora, RHEL 9 e mais recentes | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo dnf install ./KeptBox-x86_64.rpm` |
| openSUSE | [KeptBox-x86_64.rpm](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.rpm) | `sudo zypper install --allow-unsigned-rpm ./KeptBox-x86_64.rpm` |
| Arch, Manjaro, EndeavourOS | [KeptBox-x86_64.pkg.tar.zst](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-x86_64.pkg.tar.zst) | `sudo pacman -U KeptBox-x86_64.pkg.tar.zst` |

**O AppImage** é um único arquivo que roda sem ser instalado. Coloque-o onde ele possa ficar, como em uma pasta *Applications* na sua pasta pessoal. Clique com o botão direito nele, abra as propriedades e permita que ele seja executado como programa (ou `chmod +x KeptBox-x86_64.AppImage`), depois clique duas vezes nele. Ele se adiciona ao menu. Aparece que o FUSE está faltando? Instale o `fuse3` ou inicie-o com `--appimage-extract-and-run`.

### Novas versões com as atualizações do seu sistema {#repository}

Adicione o repositório de pacotes do KeptBox uma vez, e as novas versões do programa de computador vêm junto com as outras atualizações do seu sistema. Ele é assinado, então o seu sistema recusa pacotes que não são nossos.
Não importa se o KeptBox já está instalado.

**Debian, Ubuntu, Mint**

```sh
sudo wget -O /etc/apt/keyrings/keptbox.asc https://keptbox.github.io/keptbox/apt/keptbox.asc
echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/keptbox.asc] https://keptbox.github.io/keptbox/apt stable main" | sudo tee /etc/apt/sources.list.d/keptbox.list
sudo apt update
sudo apt install keptbox-desktop
```

**Fedora, RHEL**

```sh
sudo curl -fo /etc/yum.repos.d/keptbox.repo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo dnf install keptbox-desktop
```

**openSUSE**

```sh
sudo zypper addrepo https://keptbox.github.io/keptbox/rpm/keptbox.repo
sudo zypper install keptbox-desktop
```

`dnf` e `zypper` perguntam uma vez se deve confiar na chave dos pacotes do KeptBox.

## Iniciar {#start}

1. Abra o KeptBox e faça login com o endereço do seu servidor e a sua conta.
2. Escolha o que sincronizar: todos os seus arquivos ou algumas pastas.
3. Feche a janela. O KeptBox continua na bandeja, perto do relógio (no Mac, na barra de menu). Ele inicia com o computador de agora em diante; você pode desativar isso nas configurações.

**Mais de um disco no servidor?** Escolha em **Disco no servidor** onde a pasta fica. Enquanto um disco não está conectado, a pasta dele espera, e nada é excluído de nenhum dos lados.

O que você altera no computador aparece no servidor cerca de dois segundos depois, e vice-versa.

### Nos dois sentidos, ou apenas backup {#backup-only}

Você escolhe isso para cada pasta ao adicioná-la e pode mudar depois em **Folders**:

| O que acontece | Keep both the same | Back up only |
| --- | --- | --- |
| Um arquivo é novo ou alterado no computador | Vai para o servidor | Vai para o servidor, e o antigo fica nas suas [versões](/use/undo#old-versions) |
| Um arquivo é excluído no computador | Vai para a lixeira no servidor | Fica no servidor |
| Um arquivo é novo ou alterado no servidor | Vem para o computador | Não vem |
| Um arquivo é excluído no servidor | Também sai do computador | Fica no computador e só é enviado de novo quando você o altera |

Veja [abaixo](#into-the-vault) uma terceira opção, **Back up into the vault**.

Mudar isso não exclui nada. Quando você volta para **Keep both the same**, o que está apenas no servidor também vem para o computador.

### Apenas algumas pastas ou arquivos {#only-some}

Em **Folders**, você pode deixar subpastas de fora: elas ficam no servidor e não ocupam espaço aqui.

Em **Files to sync** (ou **Files to back up**), você escolhe quais arquivos vão, para cada pasta:

- **Only what I choose**: apenas fotos, vídeos, músicas ou documentos, ou arquivos pelo final do nome, como `mp3, flac`.
- **All but what I choose**: tudo exceto esses, como `iso, zip`.
- **Hidden files**: desative e arquivos como `.env` ou `.git` ficam onde estão.

Isso nunca exclui um arquivo. Um arquivo que deixa de ser sincronizado continua no computador e no servidor, e as alterações nele não passam mais de um para o outro.

**Files on demand** (Linux) mostra todos os arquivos e baixa um quando você o abre. Precisa do `fuse3`. Ative-o ao adicionar uma pasta ou mais tarde em **Folders**.

### Para o cofre {#into-the-vault}

Você pode fazer backup de uma pasta no seu [cofre](/use/vault), onde nem o servidor consegue ler o conteúdo dela. Ao adicionar a pasta, escolha **Back up into the vault** e
digite a senha do cofre uma única vez. Daí em diante, o backup é automático, mesmo com o cofre trancado.

- Cada arquivo é criptografado no computador antes do envio. O computador não guarda a senha nem uma chave que abra o cofre e não consegue ler o que está nele.
- **Os arquivos no computador ficam como estão** e qualquer pessoa que usar o computador pode lê-los. Se houver risco de perda ou roubo, criptografe também o disco do computador.
- O que você exclui ou renomeia no computador continua no cofre. Quando você altera um arquivo, o cofre guarda a versão mais recente.
- O que você exclui no cofre não volta sozinho. Se você excluir do cofre todos os arquivos de uma pasta, todos serão enviados de novo.
- Perdeu o computador? Abra o cofre no navegador ou no aplicativo e remova o computador da lista em **Dispositivos**.

Se você já sincroniza uma pasta ou faz backup dela, essa opção não move a pasta para o cofre. Primeiro, pare de sincronizar a pasta. Depois, adicione-a de novo com **Back up into the vault** e exclua a cópia
sem criptografia do servidor e da lixeira dele.

## Área de trabalho, Documentos e Imagens {#own-folders}

**Fazer backup deste computador**, na página inicial e em **Pastas**, mantém essas três pastas no seu servidor na hora. Elas continuam onde estão. No servidor, elas ficam
em uma pasta com o nome do computador. Elas têm apenas backup, então o que você exclui no computador fica no servidor; escolha **Keep both the same** se quiser de outro jeito. Você também mantém todo o conteúdo de **Meus arquivos** neste computador? Nesse caso, a pasta com o nome do computador fica de fora da sincronização para que nada fique duplicado no computador. Pastas mantidas pelo OneDrive ficam de fora, assim como as bibliotecas de Fotos, Música e TV no Mac.

## Na bateria {#on-battery}

**Configurações → Pausar na bateria**: nada é enviado nem baixado até o computador voltar para a tomada. **Retomar** continua na hora.

## No seu gerenciador de arquivos {#in-your-file-manager}

**No Windows e no Mac** há duas opções nas configurações:

- **Ícones de status nos arquivos**: um visto verde está no servidor, setas azuis estão a caminho de lá, vermelho não pode ser mantido. No Mac, o macOS pergunta uma vez em Configurações do Sistema; com o botão direito também há um menu do KeptBox. No Windows, um administrador confirma uma vez. Saia da conta e entre de novo se os ícones não aparecerem.
- **Mostrar como um disco**: suas pastas do KeptBox à esquerda do Explorador de Arquivos e em Este PC, ou na barra lateral do Finder.

**No Dolphin**, o gerenciador de arquivos do KDE, cada arquivo mostra se está no servidor, e com o botão direito há um menu do KeptBox. Ative em **Settings → Show in Dolphin**. Precisa do KDE Plasma 6.

## No menu Compartilhar {#in-the-share-menu}

Arquivos que não estão em nenhuma das suas pastas do KeptBox podem ser enviados de onde estão. Selecione-os, abra o menu Compartilhar e escolha KeptBox. Uma pequena janela mostra os arquivos e pergunta para qual pasta no seu servidor eles vão; ela lembra da última. Nada no servidor é substituído: um arquivo cujo nome já está em uso recebe um número.

- **Linux, KDE**: clique com o botão direito, **Compartilhar → Enviar para o KeptBox**. Ative **Configurações → Mostrar no Dolphin** primeiro, e saia e entre na sessão uma vez. No Thunar fica em **Enviar para**, no Nemo no menu do botão direito, no Arquivos do GNOME em **Scripts**.
- **Mac**: clique com o botão direito, **Compartilhar → KeptBox**. Ative **Configurações → KeptBox no menu Compartilhar** primeiro.
- **Windows**: clique com o botão direito, **Enviar para → KeptBox**. No Windows 11 fica em **Mostrar mais opções**.

## Novas versões {#new-versions}

Uma vez por dia, o KeptBox procura uma nova versão no GitHub e a mostra na sua janela. Você pode desativar isso nas configurações, ou clicar em **Verificar agora** ali. Nada é instalado por conta própria:

- O AppImage é substituído quando você clica em **Install**, após a verificação da assinatura. Depois clique em **Start again**. O AppImageUpdate e programas semelhantes também podem atualizá-lo, baixando apenas o que mudou.
- Um pacote para Linux vem com as atualizações do seu sistema se você adicionou [o repositório](#repository).
- No Windows, no Mac e para um pacote sem o repositório, **Download** abre a página da versão. Instale a nova como a primeira.

## Remover {#remove-it}

No Windows: **Configurações → Aplicativos → Aplicativos instalados → KeptBox → Desinstalar**.

No Mac: desative **Iniciar com o computador** e **Mostrar como um disco** nas configurações, feche o KeptBox pela barra de menu e mova-o de Aplicativos para o lixo.

No Linux: `sudo apt remove keptbox-desktop`, `sudo dnf remove keptbox-desktop`, `sudo zypper remove keptbox-desktop` ou `sudo pacman -R keptbox-desktop`. Exclua o AppImage. Suas pastas sincronizadas ficam como estão, no computador e no servidor. As configurações ficam em `~/.config/KeptBox`, no Windows em `%AppData%\KeptBox`, no Mac em `~/Library/Application Support/KeptBox`.
