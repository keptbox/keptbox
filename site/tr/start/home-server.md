---
description: KeptBox'ı CasaOS, ZimaOS, umbrelOS, Portainer, Dockge ve diğer ev sunucusu sistemlerine kurun.
---

# Ev sunucusu sistemine kurulum

CasaOS, ZimaOS, umbrelOS ve benzeri sistemler sunucunuzdaki uygulamaları tek bir sayfada toplar. Docker uygulamalarını çalıştırırlar, yani KeptBox'ı da.

## CasaOS ve ZimaOS {#casaos-and-zimaos}

1. **Uygulama Mağazası**'nı açın, **Özel Kurulum**'a girin ve içe aktarma düğmesini seçin.
2. Bu dosyayı **Docker Compose** alanına yapıştırıp onaylayın:

<<< ../../../deploy/casaos/docker-compose.yml

3. Kurulumu yapın ve KeptBox'ı başlangıç sayfasından açın.

Dosyalarınız `/DATA/AppData/keptbox/data/files/<username>/` altında. Dosyaları başka bir diskte tutmak istiyorsanız kurulumdan önce volume tanımında `:` işaretinden önceki yolu değiştirin; örneğin `/DATA/AppData/keptbox/data` yerine `/mnt/hdd/keptbox` yazın.

## umbrelOS {#umbrelos}

1. **Uygulama Mağazası**'nı açın. Ardından **⋯** menüsünden **Topluluk Uygulama Mağazaları**'nı seçin.
2. Şu adresi ekleyin: `https://github.com/keptbox/umbrel-app-store`
3. KeptBox mağazasını açın, KeptBox'ı kurun ve ilk hesabı oluşturun.

Dosyalarınız Umbrel'de uygulamanın veri klasöründe, `data/keptbox/files/<username>/` altında bulunur.

## Portainer, Dockge ve diğerleri {#portainer-dockge-and-others}

Docker Compose dosyasını kabul eden her sistemde KeptBox'ı çalıştırabilirsiniz. Yeni bir stack oluşturun ve şunu yapıştırın:

<<< ../../../deploy/compose.yml

Bu durumda `./data` klasörü stack dosyasının yanında yer alır. Dosyalarınız başka bir yerde olsun istiyorsanız bunun yerine tam bir yol yazın.

Sonraki: [İlk adımlar](/start/first-steps).
