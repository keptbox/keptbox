---
layout: home
title: Seus arquivos e fotos, hospedados no seu próprio servidor
titleTemplate: KeptBox
description: "O KeptBox é um lar gratuito, de código aberto e auto-hospedado para seus arquivos e fotos: um pequeno servidor só seu, um aplicativo web, um aplicativo Android com backup de fotos e programas para Windows, macOS e Linux. Uma alternativa ao Nextcloud quando o que você precisa são arquivos e fotos."
home:
  badge: Gratuito e de código aberto
  title: Seus arquivos,
  accent: em casa.
  lead: Todos os seus arquivos e fotos em um pequeno servidor só seu. Na web, no celular e no computador, compartilhados com quem você escolher.
  actions:
    - icon: download
      text: Começar
      link: /pt/start/docker
    - icon: smartphone
      text: App para Android
      link: /pt/download
    - icon: sparkles
      text: Deixe uma IA configurar com você
      link: /pt/start/ai
  webAlt: A página Meus arquivos do aplicativo web
  phoneAlt: A página Início do aplicativo Android
  facts:
    - icon: scale
      text: Código aberto, gratuito para sempre
    - icon: eye-off
      text: Sem anúncios, sem rastreamento
    - icon: folder
      text: Arquivos comuns no seu disco
    - icon: cpu
      text: Roda em um Raspberry Pi
  featuresTitle: Tudo em um só lugar, e o lugar é seu
  features:
    - icon: camera
      title: Fotos seguras assim que você tira
      text: O app Android faz backup da câmera e das pastas que você escolher, mesmo fechado.
      link: /pt/use/phone-backup
    - icon: image
      title: Cada foto, fácil de encontrar
      text: Por dia, no mapa, em álbuns, pelas pessoas que aparecem nas fotos e pelas palavras escritas nelas.
      link: /pt/use/photos
    - icon: monitor
      title: No computador também
      text: Um programa para Windows, macOS e Linux mantém suas pastas iguais no computador e no servidor ou só faz backup delas.
      link: /pt/use/computer
    - icon: undo-2
      title: Erros podem ser desfeitos
      text: Lixeira, versões antigas e o Rewind, que devolve uma pasta inteira ao que era.
      link: /pt/use/undo
    - icon: users
      title: Feito para a família
      text: Uma conta para cada pessoa, pastas e álbuns para compartilhar, links para todo mundo.
      link: /pt/use/sharing
    - icon: lock
      title: Um cofre para o que é só seu
      text: Criptografado no seu dispositivo antes de ser enviado. Nem o seu servidor consegue ler.
      link: /pt/use/vault
    - icon: disc-3
      title: Suas músicas também
      text: Por álbum e artista, com capas, fila de reprodução e temporizador para dormir. Na web, no celular e offline.
      link: /pt/use/music
    - icon: package
      title: É fácil trazer seus arquivos
      text: Do Nextcloud, Immich, Google Takeout, Dropbox ou de um NAS, com datas e álbuns.
      link: /pt/use/bring-in
    - icon: hard-drive
      title: Livre para sair quando quiser
      text: Cada arquivo é um arquivo comum em uma pasta comum. Se deixar o KeptBox, tudo continua lá.
      link: /pt/about/leaving
  film:
    title: KeptBox em 72 segundos
    text: Telas reais, uma família fictícia.
    play: Assistir ao vídeo
  screensTitle: Dê uma olhada
  android:
    title: No seu celular, como qualquer outro app
    text: Toda a sua biblioteca no bolso, e cada foto nova em casa antes mesmo de você chegar.
    points:
      - Faz backup da câmera, do WhatsApp e de qualquer outra pasta em segundo plano
      - Mantém no celular os arquivos que você escolher, para quando estiver sem conexão
      - Abre com sua digital, se você quiser
    apk: https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.apk
    download: Baixar para Android
    how: Como instalar
    link: /pt/start/android
    scan: "No computador? Escaneie isto com o celular."
    photosAlt: Fotos no aplicativo Android
    backupAlt: A página Backup do aplicativo
  install:
    title: Funcionando em poucos minutos
    text: "Um único programa, com o aplicativo web e o banco de dados dentro. Com o Docker, é só isto:"
    copy: Copiar
    ways:
      - icon: container
        title: Docker
        text: O jeito mais simples, em qualquer servidor Linux.
        link: /pt/start/docker
      - icon: terminal
        title: Linux e Raspberry Pi
        text: Um arquivo e um serviço, sem Docker.
        link: /pt/start/linux
      - icon: server
        title: CasaOS e outros
        text: Pela página de aplicativos do seu servidor doméstico.
        link: /pt/start/home-server
      - icon: sparkles
        title: Com uma IA ao seu lado
        text: Ela pergunta, explica e guia você passo a passo.
        link: /pt/start/ai
  trust:
    title: Feito para confiar no que importa
    text: Um engenheiro de software sênior e uma IA trabalhando em equipe. O KeptBox é usado todos os dias em um servidor doméstico real e em celulares reais, e tudo o que ele faz pode ser lido e verificado.
    numbers:
      - number: "3.800+"
        text: testes automatizados passam antes de cada alteração
      - number: "2"
        text: execuções completas dos testes do servidor, em SQLite e em PostgreSQL
      - number: "110+"
        text: decisões registradas por escrito com seus motivos
      - number: "0"
        text: anúncios, rastreadores e contas conosco
  feedback:
    title: Algo estranho ou faltando?
    text: Conte para nós. O KeptBox melhora a cada relato, e você não precisa entender de tecnologia para escrever um.
    actions:
      - icon: bug
        text: Relatar um problema
        link: https://github.com/keptbox/keptbox/issues/new?template=problem.yml
      - icon: lightbulb
        text: Sugerir uma ideia
        link: https://github.com/keptbox/keptbox/issues/new?template=idea.yml
      - icon: milestone
        text: O que vem por aí
        link: /pt/about/roadmap
  support:
    title: Gratuito para todos, mantido por quem gosta
    text: Sem anúncios e sem investidores. Se o KeptBox é útil para você, ajude a mantê-lo no ar. Uma estrela ou uma boa recomendação também contam.
    actions:
      - icon: heart
        text: Apoiar o KeptBox
        link: /pt/about/support
      - icon: share-2
        text: Contar para um amigo
        link: /pt/about/support#share-it
gallery:
  - name: my-files
    text: Meus arquivos
  - name: phone-files
    text: Meus arquivos no celular
    phone: true
  - name: photos
    text: Cada foto, pelo dia em que foi tirada
  - name: map
    text: Fotos no mapa
  - name: share
    text: Compartilhando com um link ou com pessoas
  - name: phone-map
    text: O mapa no celular
    phone: true
  - name: rewind
    text: "Rewind: seus arquivos como estavam"
  - name: search
    text: Pesquisa, inclusive dentro de documentos
  - name: vault
    text: O cofre, que o servidor não consegue ler
  - name: administration
    text: Pessoas, discos e backups
---
