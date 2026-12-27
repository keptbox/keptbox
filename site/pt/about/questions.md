# Perguntas

### É gratuito? {#is-it-free}

Sim. O KeptBox é software livre sob a licença AGPL-3.0. Os recursos de que as pessoas precisam nunca serão pagos, e nenhum recurso gratuito vai passar a exigir pagamento. Se ele for útil para você, você pode [apoiar o projeto](https://github.com/keptbox/keptbox#support-keptbox).

### Em quais aparelhos funciona? {#which-devices-does-it-work-on}

O servidor roda no Linux. Para acessar o KeptBox, você pode usar o aplicativo web em qualquer navegador, o aplicativo Android ou o [programa para Windows, macOS e Linux](/use/computer).

### Funciona no iPhone? {#does-it-work-on-an-iphone}

Sim, pelo navegador. Abra o endereço do seu servidor no Safari. Lá você vê seus arquivos, fotos, álbuns e músicas e pode compartilhar e enviar arquivos. As fotos novas ainda não vão sozinhas
para o servidor. Para isso, é preciso um aplicativo que está [nos planos](/about/roadmap). No Android, isso já funciona.

### É para fotos ou para arquivos? {#is-it-for-photos-or-for-files}

Para os dois, tudo no mesmo lugar. Você pode ver as fotos na linha do tempo, por pessoa, no mapa, em álbuns e nas lembranças, pesquisar pelas palavras que aparecem nas imagens e remover
fotos duplicadas. Para os arquivos, há pastas, busca dentro dos documentos, versões antigas, compartilhamento e WebDAV. [Tudo o que o KeptBox faz](/start/features)

### Posso usar as fotos e os arquivos que já tenho? {#can-it-use-the-photos-and-files-i-already-have}

Sim. Basta [anexar um disco](/run/disks) ou copiar uma pasta para `files/<username>/`. Tudo aparece como está. Se você usa outro serviço, o KeptBox
[traz seus arquivos de lá](/use/bring-in). No caso do Immich, traz também os álbuns, os favoritos e os nomes das pessoas.

### É seguro guardar meus arquivos no KeptBox? {#is-it-safe-to-keep-my-files-in-it}

Seus arquivos continuam sendo arquivos comuns no seu disco. Você pode desfazer exclusões e substituições e até restaurar uma pasta inteira. Antes de cada alteração, o KeptBox precisa passar em mais de 3.800 testes
automatizados. A equipe também ataca de propósito o código que protege arquivos, contas e links. [Como isso é verificado](/about/security)

Mantenha sempre uma segunda cópia dos arquivos, onde quer que você os guarde. Se você indicar um destino, o KeptBox faz [um backup toda noite](/run/backups).

### Posso continuar usando a pasta com outros programas? {#can-i-keep-using-the-folder-with-other-programs}

Sim. Altere os arquivos em `files/<username>/` como quiser, e o KeptBox acompanha tudo. Porém, arquivos alterados por lá não guardam versões antigas, porque o KeptBox só percebe a mudança depois que ela já aconteceu.

### Onde ele pode rodar? {#where-can-it-run}

Em um servidor Linux com processador de 64 bits: Ubuntu, Debian, Fedora ou outro, em um PC, em um Raspberry Pi ou em um servidor alugado. Em um NAS que roda Docker e tem processador de 64 bits, a imagem também deve funcionar.

### Funciona sem internet? {#does-it-work-without-the-internet}

Sim, em casa tudo funciona na sua própria rede. Só as imagens do mapa precisam de internet.

### Várias pessoas podem usar? {#can-several-people-use-it}

Sim. Cada uma tem uma [conta](/run/people) com seus próprios arquivos, e vocês podem [compartilhar](/use/sharing) pastas e álbuns.

### O que acontece quando o disco enche? {#what-happens-when-the-disk-is-full}

Os envios passam a ser recusados um pouco antes de o disco lotar por completo, para que ainda dê para gravar no banco de dados e você consiga entrar e excluir arquivos.

### Quem faz o KeptBox? {#who-makes-it}

Um engenheiro de software sênior e o Claude, uma IA, trabalhando em equipe. O engenheiro decide o que o KeptBox é e como deve funcionar na prática, usa o sistema todos os dias em um servidor doméstico real e em celulares reais, testa cada compilação e devolve o que não está bom o suficiente. O KeptBox é o resultado de centenas dessas rodadas.

Cada alteração precisa passar em todos os testes, e cada decisão fica [registrada com seus motivos](https://github.com/keptbox/keptbox/tree/main/docs/adr), para você poder avaliar o trabalho por conta própria.
