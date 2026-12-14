# Perguntas

### É gratuito? {#is-it-free}

Sim. O KeptBox é software livre sob a licença AGPL-3.0. Os recursos de que as pessoas precisam nunca serão pagos, e nenhum recurso gratuito vai passar a exigir pagamento. Se ele for útil para você, você pode [apoiar o projeto](https://github.com/keptbox/keptbox#support-keptbox).

### Existe um aplicativo para iPhone? E para computador? {#is-there-an-app-for-iphone-for-my-computer}

Ainda não. No iPhone, use o aplicativo web pelo navegador. No computador, use o aplicativo web ou acesse seus arquivos como uma [unidade de rede](/use/webdav). Um programa para computador e um aplicativo para iOS estão [nos planos](/about/roadmap).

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

Um engenheiro de software sênior e o Claude, uma IA, trabalhando em equipe. O engenheiro decide o que o KeptBox é e como deve funcionar na prática, usa o sistema todos os dias em um servidor doméstico real e em celulares reais, testa cada compilação e devolve o que não está bom o suficiente. O Claude escreve a maior parte do código. O KeptBox é o resultado de centenas dessas rodadas.

Cada alteração precisa passar em todos os testes, e cada decisão fica [registrada com seus motivos](https://github.com/keptbox/keptbox/tree/main/docs/adr), para você poder avaliar o trabalho por conta própria.
