# Backup do celular

O aplicativo para Android envia suas fotos, seus vídeos e qualquer pasta que você escolher para o seu servidor, mesmo quando está fechado.

<Shot phone name="phone-backup" alt="A página de Backup do aplicativo" />

## Ativar {#turn-it-on}

1. No aplicativo, abra *Configurações → Backup*, toque em **Fotos e vídeos** e ative **Fazer backup de fotos novas**.
2. Em **Álbuns de fotos**, escolha quais álbuns do celular devem ser enviados. Eles também podem virar álbuns no KeptBox.
3. Permita que o aplicativo **rode em segundo plano** quando ele pedir. Muitos celulares encerram aplicativos para economizar bateria, e aí os backups só funcionam enquanto o aplicativo está aberto.

As fotos são enviadas logo depois de tiradas e aguardam o Wi-Fi. Com **Também nos dados móveis**, elas são enviadas sem Wi-Fi também, e aí os vídeos têm uma opção própria.

## Outras pastas {#other-folders}

**Adicionar uma pasta**, na página de Backup, aceita qualquer pasta do celular, como a de imagens do WhatsApp. Cada pasta tem o seu próprio cartão e, atrás dele, suas próprias opções: para onde vai (**Meus arquivos** ou o [cofre](/use/vault)), quando é enviada, se também usa dados móveis e quantas cópias antigas manter.

## Para todos eles {#for-all-of-them}

Estas opções ficam na página de Backup, abaixo das pastas, e valem para fotos e pastas juntos:

- **Limite mensal de dados móveis**: quanto os backups podem enviar pelos dados móveis. Um arquivo que ultrapassaria esse limite não começa a ser enviado e aguarda o Wi-Fi. Escolha um valor ou digite o seu, em MB ou GB.
- **Só enquanto carrega**: tudo aguarda o carregador.

**Fazer backup de tudo agora**, abaixo das suas pastas, não espera o horário previsto. **Enviados recentemente**, no rodapé da página, lista o que foi enviado por último.

## Liberar espaço {#free-up-space}

**Liberar espaço** lista o que está no celular e também já está no seu servidor, e apaga do celular se você confirmar. A verificação não é feita só pelo nome: o servidor lê a própria cópia e compara byte a byte com a do celular, uma vez ao montar a lista e outra logo antes de apagar. Se o servidor não puder ser alcançado, nada é apagado.

::: warning
Depois disso, o servidor passa a ter a única cópia. Tenha um [backup do servidor](/run/backups) antes.
:::

## Se não estiver funcionando {#if-it-does-not-run}

- **Está aguardando?** A página de Backup informa o motivo: Wi-Fi, carregador ou o celular esfriar.
- **O celular está encerrando o app?** Procure as configurações de bateria do KeptBox nas configurações do próprio celular e permita que ele rode em segundo plano sem restrições.
- *Configurações → Registros* mostra o que o aplicativo fez e quando.
