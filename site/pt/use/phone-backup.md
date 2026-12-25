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

Se você mudar isso depois, o aplicativo pergunta se as fotos que já estão no servidor também devem ser movidas e mostra um exemplo: onde uma delas está e para onde vai. Nada é excluído nem enviado de novo, e o que está nos seus álbuns e favoritas continua lá. Se você disser não, ainda pode fazer isso depois na mesma página.

**Álbuns de fotos** também informam quanto de cada álbum tem backup. **Verificar tudo novamente** procura cada foto no seu servidor e envia o que falta, inclusive o que você excluiu lá.

## Outras pastas {#other-folders}

**Adicionar uma pasta**, na página de Backup, aceita qualquer pasta do celular, como a de imagens do WhatsApp. Cada pasta tem o seu próprio cartão e, atrás dele, suas próprias opções: para onde vai (**Meus arquivos** ou o [cofre](/use/vault)), quando é enviada, se também usa dados móveis e quantas cópias antigas manter. Com uma data em **A partir de qual data**, os arquivos modificados pela última vez antes dela ficam apenas no celular.

Um álbum ou uma pasta também pode ir para uma pasta que alguém no seu servidor compartilha com você: toque no destino e escolha **Compartilhados comigo**. Se ela não for mais compartilhada com você, essa parte espera e avisa.

## Para todos eles {#for-all-of-them}

Estas opções ficam na página de Backup, abaixo das pastas, e valem para fotos e pastas juntos:

- **Limite mensal de dados móveis**: quanto os backups podem enviar pelos dados móveis. Um arquivo que ultrapassaria esse limite não começa a ser enviado e aguarda o Wi-Fi. Escolha um valor ou digite o seu, em MB ou GB.
- **Só enquanto carrega**: tudo aguarda o carregador.
- **Bateria**: com 15% ou menos, ou enquanto a economia de bateria do celular estiver ligada, o backup faz uma pausa e continua sozinho depois. No carregador, ou quando você mesmo inicia, ele roda mesmo assim.
- **Backup noturno**: para o primeiro backup grande. A tela escurece e fica ligada, vários arquivos vão de uma vez e, de manhã, ele diz o que foi e o que não foi. Coloque o celular no carregador.
- **Resumo semanal**, em **Velocidade e notificações**: uma vez por semana, uma notificação diz o que teve backup e o que não teve.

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

## Se não estiver funcionando {#if-it-does-not-run}

- **Está aguardando?** A página de Backup e **Tarefas** (em Configurações) informam o motivo, e quantos arquivos: Wi-Fi, o carregador, a bateria, o celular esfriar, ou algo que você precise resolver, como um servidor cujo disco está cheio.
- **O celular está encerrando o app?** Procure as configurações de bateria do KeptBox nas configurações do próprio celular e permita que ele rode em segundo plano sem restrições.
- *Configurações → Registros* mostra o que o aplicativo fez e quando.
