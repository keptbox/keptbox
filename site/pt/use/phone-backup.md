# Backup do celular

O aplicativo para Android envia suas fotos, seus vídeos e qualquer pasta que você escolher para o seu servidor, mesmo quando está fechado.

<Shot phone name="phone-backup" alt="A página de Backup do aplicativo" />

## Ativar {#turn-it-on}

1. No aplicativo, abra *Configurações → Backup*, toque em **Fotos e vídeos** e ative **Fazer backup de fotos novas**.
2. Em **Álbuns de fotos**, escolha quais álbuns do celular devem ser enviados. Eles também podem virar álbuns no KeptBox. Um álbum vazio fica de fora, a menos que você ative **Criar também álbuns vazios**.
3. Permita que o aplicativo **rode em segundo plano** quando ele pedir. Muitos celulares encerram aplicativos para economizar bateria, e aí os backups só funcionam enquanto o aplicativo está aberto.

As fotos são enviadas logo depois de tiradas e aguardam o Wi-Fi. Com **Também nos dados móveis**, elas são enviadas sem Wi-Fi também, e aí os vídeos têm uma opção própria.

O aplicativo não percorre seus álbuns toda vez: ele pergunta ao celular o que é novo e envia só isso. Se não houver nada novo, abrir o aplicativo não inicia nada. Uma vez por semana, enquanto o celular carrega, ele olha todas as fotos para ter certeza de que nenhuma ficou de fora.

Uma foto que você edita no celular é enviada de novo. A que foi enviada antes continua no seu servidor também.

**Quais fotos vão**: todas, as que você tirar de hoje em diante ou as de uma data que você escolher. As mais antigas ficam só no celular. Uma foto que você mesmo envia vai sempre, por mais antiga que seja.

**Pastas no servidor**: tudo vai para uma pasta principal, como *Photos*. Dentro dela, você pode ter uma pasta para cada álbum ou nenhuma, e pastas por ano, por mês ou por dia. Você também escolhe o que vem primeiro: *Photos/Camera/2026* ou *Photos/2026/Camera*. A página mostra como vai ficar. Um álbum ainda pode ter uma pasta própria em outro lugar.

Se você mudar isso depois, o aplicativo pergunta se as fotos que já estão no servidor também devem ser movidas e mostra como as pastas vão
ficar, com quantas fotos em cada uma. Nada é excluído nem enviado de novo, e o que está nos seus álbuns e favoritas continua lá. Se você disser
não, ainda pode fazer isso depois na mesma página.

Isso vale também para as fotos que vieram do Immich. O álbum de cada uma é o que o seu celular diz se ele tiver a foto, ou então o álbum do
KeptBox em que ela está. Uma foto sem álbum fica na pasta do ano dela, e o aplicativo avisa quantas são.

**Álbuns de fotos** também informam quanto de cada álbum tem backup. **Verificar tudo novamente** procura cada foto no seu servidor e envia o que falta, inclusive o que você excluiu lá.

## Outras pastas {#other-folders}

**Adicionar uma pasta**, na página de Backup, aceita qualquer pasta do celular, como a de imagens do WhatsApp. Cada pasta tem o seu próprio cartão e, atrás dele, suas próprias opções: para onde vai (**Meus arquivos** ou o [cofre](/use/vault)), quando é enviada, se também usa dados móveis e quantas cópias antigas manter.

**O que vai** depende de você. Uma pasta nova espera até você sair da página dela, para dar tempo de escolher:

- **A partir de qual data**: os arquivos modificados pela última vez antes dela ficam apenas no celular.
- **Subpastas**: desative as que devem ficar, como *Download* sem *Download/Telegram*. Uma subpasta nova também vai, até você desativá-la.
- **Ignorado**: arquivos ocultos, tipos de arquivo, palavras no nome e arquivos maiores ou menores que um tamanho.

Deixar algo de fora nunca exclui o que já está no seu servidor.

**Outro horário** dá à pasta um segundo horário, ou mais: dias úteis às 23:00 e fim de semana às 10:00.

**Ver o que seria enviado** percorre a pasta e não muda nada. Ele diz quantos arquivos iriam e quanto espaço ocupam, de quais subpastas e por que
o restante fica.

**Comparar do início** é para quando parecer que falta algo no seu servidor. Cada arquivo é procurado lá, e o que falta é
enviado de novo, inclusive o que você excluiu lá. O que já está lá não é enviado duas vezes.

O mesmo vale para as pastas que vão para o cofre. O que você exclui lá não volta sozinho. Para enviar esses arquivos de novo, toque em
**Comparar do início**. Se você esvaziar o cofre por completo, tudo será enviado de novo.

### Remover do celular após enviar {#remove-from-the-phone-after-sending}

Para gravações de tela, gravações de voz ou downloads, uma pasta pode se esvaziar sozinha: **Remover após enviar**, depois de um dia, uma semana ou do tempo que você disser. Fica
desativado até você ativar, e o Android pede permissão para essa pasta.

Antes de um arquivo sair, o seu servidor lê a própria cópia de novo e compara com a do celular. Só o que for igual, e não tiver sido alterado nem
enviado há pouco tempo, sai do celular. Depois disso, o servidor passa a ter a única cópia, então [faça backup do servidor](/run/backups) também.
Se um arquivo novo depois tiver o nome de um que saiu, ele vai ao lado como *Recording 1 (2)* e nunca no lugar dele.

Não dá para ativar isso em uma pasta que vai para o cofre ou para uma pasta que alguém compartilha com você.

### Um celular novo {#a-new-phone}

O seu servidor guarda as configurações dessas pastas. Em um celular novo, ou depois de instalar o aplicativo de novo, a página de Backup oferece
configurá-las como estavam. O Android não deixa nenhum aplicativo entrar em uma pasta sozinho, então você abre cada uma uma vez; o aplicativo começa no lugar certo. Isso também fica em
**Adicionar uma pasta**. Pastas que vão para o cofre não entram aqui: o servidor não sabe nada sobre elas.

Um álbum ou uma pasta também pode ir para uma pasta que alguém no seu servidor compartilha com você: toque no destino e escolha **Compartilhados comigo**. Se ela não for mais compartilhada com você, essa parte espera e avisa.

## Para todos eles {#for-all-of-them}

Estas opções ficam na página de Backup, abaixo das pastas, e valem para fotos e pastas juntos:

- **Limite mensal de dados móveis**: quanto os backups podem enviar pelos dados móveis. Um arquivo que ultrapassaria esse limite não começa a ser enviado e aguarda o Wi-Fi. Escolha um valor ou digite o seu, em MB ou GB.
- **Só enquanto carrega**: tudo aguarda o carregador.
- **Bateria**: com 15% ou menos, ou enquanto a economia de bateria do celular estiver ligada, o backup faz uma pausa e continua sozinho depois. No carregador, ou quando você mesmo inicia, ele roda mesmo assim.
- **Backup noturno**: para o primeiro backup grande. A tela escurece e fica ligada, vários arquivos vão de uma vez e, de manhã, ele diz o que foi e o que não foi. Coloque o celular no carregador.
- **Resumo semanal**, em **Velocidade e notificações**: uma vez por semana, uma notificação diz o que teve backup e o que não teve.

- **Botão nas configurações rápidas**, em **Velocidade e notificações**: *Fazer backup agora* ao lado do Wi-Fi, quando você puxa a tela para baixo. Começa sem precisar abrir o aplicativo.

**Fazer backup de tudo agora**, abaixo das suas pastas, não espera o horário previsto. **Enviados recentemente**, no rodapé da página, lista o que foi enviado por último.

## Liberar espaço {#free-up-space}

**Liberar espaço** mostra o que está no celular e também no seu servidor, os maiores primeiro. Escolha o que pode sair e toque na lixeira: o arquivo sai
do celular na hora e de vez, para liberar o espaço, e continua no seu servidor.
A lista usa o que o aplicativo anotou quando enviou cada arquivo, então abre sem espera. Na hora de excluir, ele não confia só nessa anotação: o servidor
lê a própria cópia e compara byte a byte com a do celular, logo antes de cada arquivo sair. O que não for igual fica no celular e,
se o servidor não puder ser alcançado, nada é apagado.

Fotos que chegaram ao servidor de outro jeito, copiadas de um computador, por exemplo, ainda não estão na lista. **Procurar**, abaixo dela, encontra essas fotos.

::: warning
Depois disso, o servidor passa a ter a única cópia. Tenha um [backup do servidor](/run/backups) antes.
:::

## Depois de restaurar o servidor a partir de um backup {#after-the-server-was-put-back-from-a-backup}

O aplicativo percebe quando o backup restaurado é anterior aos últimos envios do celular ou quando o servidor foi configurado do zero no mesmo endereço.
Ele reenvia automaticamente o que falta, inclusive para os álbuns. As fotos que você excluiu do servidor continuam excluídas.
Já no backup de uma pasta inteira, o aplicativo reenvia tudo o que falta no servidor, inclusive o que você excluiu.

Os arquivos que você guarda no celular com **Manter offline** ficam nele mesmo que já não estejam no servidor. A página **Neste telefone** indica
quais arquivos estão nessa situação e pede confirmação antes de excluir cada um. Use **Enviar para…** para colocá-los de volta no servidor. Se o servidor
não voltar mais, salve os arquivos por essa página antes de sair da conta. Ao sair, o aplicativo pede confirmação e exclui as cópias offline do celular.

## Se não estiver funcionando {#if-it-does-not-run}

- **Está aguardando?** A página de Backup e **Tarefas** (em Configurações) informam o motivo, e quantos arquivos: Wi-Fi, o carregador, a bateria, o celular esfriar, ou algo que você precise resolver, como um servidor cujo disco está cheio.
- **O celular está encerrando o app?** Procure as configurações de bateria do KeptBox nas configurações do próprio celular e permita que ele rode em segundo plano sem restrições.
- *Configurações → Registros* mostra o que o aplicativo fez e quando.
