# Desfazer erros

## A lixeira {#the-trash}

O que você exclui vai para a **Lixeira** e fica lá por 30 dias. Para trazer de volta, use **Restaurar**. O que for excluído via [WebDAV](/use/webdav) também vai para lá. Só o [cofre](/use/vault) não tem lixeira.

## Versões antigas {#old-versions}

Quando um arquivo é substituído, a versão antiga é mantida. Clique com o botão direito no arquivo e escolha **Histórico de versões…** para ver uma versão anterior, baixá-la ou restaurá-la. As versões ficam guardadas por 90 dias, e as três mais recentes de cada arquivo permanecem enquanto o arquivo existir.

Seu administrador pode alterar [por quanto tempo](/run/settings) ambos ficam guardados.

## Voltar no tempo {#rewind}

**Voltar no tempo** mostra seus arquivos como estavam no momento que você escolher. Ele fica no menu à esquerda; no aplicativo, fica em **Configurações**.
Para uma só pasta, abra o menu ⋮ dela e escolha **Voltar a uma data…**: o calendário então marca os dias em que algo mudou nessa pasta.

<Shot name="rewind" alt="Meus arquivos como estavam em uma noite anterior" />

Abra uma pasta por lá, veja os arquivos como estavam e traga algum deles de volta. Ou clique em **Deixar como estava naquele momento** para a pasta inteira. O KeptBox mostra antes o que vai mudar, e essa ação também pode ser desfeita: o que for substituído fica guardado como versão, e o que for mais novo vai para a lixeira.

Esse é o caminho de volta quando um programa altera ou criptografa milhares de arquivos.

Ele não consegue fazer tudo:

- Arquivos alterados diretamente no disco do servidor não têm versões. Eles aparecem na lista e permanecem intactos.
- Arquivos movidos ou renomeados continuam onde estão agora.
- Só é possível voltar até onde alcançam as versões e a lixeira.
- Voltar todo o *Meus arquivos* deixa o cofre e quaisquer discos adicionados intactos. Volte um disco, ou uma pasta nele, separadamente.

::: warning Não é um backup
Tudo isso fica no mesmo disco que os seus arquivos. Para um disco com defeito ou um servidor roubado, você precisa de um [backup](/run/backups).
:::

## Quando muitos arquivos mudam de uma vez {#when-many-files-change-at-once}

Se um programa altera ou exclui muitos arquivos em pouco tempo, o KeptBox avisa no topo de todas as páginas e no aplicativo. Um programa aqui
é o cliente para computador, algo conectado via WebDAV, um link público, um membro de uma pasta compartilhada ou algo que trabalha
no próprio disco. O que você mesmo faz no navegador ou no aplicativo não conta.

- **Fui eu** tira o aviso.
- **Trazê-los de volta** primeiro diz quantos arquivos voltariam e depois faz isso. Só os arquivos citados no aviso são tocados.

Se não foi você, pare o que causou isso primeiro: desligue o computador ou saia da conta em *Configurações → Dispositivos*.
